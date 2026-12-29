package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func kubeconfigPath(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func kubectl(t *testing.T, args ...string) (string, error) {
	t.Helper()
	full := append([]string{"--kubeconfig", kubeconfigPath(t)}, args...)
	cmd := exec.Command("kubectl", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("kubectl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func waitUntil(t *testing.T, timeout, interval time.Duration, desc string, fn func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastMsg string
	for time.Now().Before(deadline) {
		ok, msg := fn()
		if ok {
			return
		}
		lastMsg = msg
		time.Sleep(interval)
	}
	t.Fatalf("timed out waiting for %s (last state: %s)", desc, lastMsg)
}

const batchProbePy = `
import json, sys, urllib.request, urllib.error
url = sys.argv[1]
count = int(sys.argv[2])
header_k = sys.argv[3]
header_v = sys.argv[4]
results = []
for _ in range(count):
    headers = {"Connection": "close"}
    if header_k:
        headers[header_k] = header_v
    req = urllib.request.Request(url, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            results.append({"code": resp.status, "body": resp.read().decode("utf-8", "replace")})
    except urllib.error.HTTPError as e:
        results.append({"code": e.code, "body": e.read().decode("utf-8", "replace")})
    except Exception as e:
        results.append({"code": 0, "body": str(e)})
print(json.dumps(results))
`

type probeResult struct {
	Code int    `json:"code"`
	Body string `json:"body"`
}

func batchProbe(t *testing.T, url string, count int, headerKey, headerVal string) ([]probeResult, error) {
	t.Helper()
	out, err := kubectl(t,
		"-n", "phoenix", "exec", "-c", "caller", "deployment/phoenix-caller", "--",
		"python3", "-c", batchProbePy, url, fmt.Sprintf("%d", count), headerKey, headerVal,
	)
	if err != nil {
		return nil, err
	}
	var res []probeResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		return nil, fmt.Errorf("unmarshal probe output %q: %w", out, err)
	}
	return res, nil
}

func Test01_HeaderAndWeightedRouting(t *testing.T) {
	if _, err := kubectl(t, "-n", "phoenix", "get", "virtualservice", "phoenix-checkout"); err != nil {
		t.Fatalf("VirtualService/phoenix-checkout missing: %v", err)
	}
	if _, err := kubectl(t, "-n", "phoenix", "get", "destinationrule", "phoenix-checkout"); err != nil {
		t.Fatalf("DestinationRule/phoenix-checkout missing: %v", err)
	}

	const checkoutURL = "http://phoenix-checkout.phoenix.svc.cluster.local:8080/"

	// Header routing: x-canary: true must always hit v2.
	waitUntil(t, 45*time.Second, 2*time.Second, "x-canary: true routes 100% to v2", func() (bool, string) {
		res, err := batchProbe(t, checkoutURL, 10, "x-canary", "true")
		if err != nil {
			return false, err.Error()
		}
		v2Count := 0
		for _, r := range res {
			if r.Code == 200 && strings.Contains(r.Body, `"version":"v2"`) {
				v2Count++
			}
		}
		if v2Count == 10 {
			return true, ""
		}
		return false, fmt.Sprintf("v2Count=%d/10", v2Count)
	})

	// Weighted routing: 80/20 split should send majority to v1 and non-zero traffic to v2.
	waitUntil(t, 45*time.Second, 2*time.Second, "weighted default route shifts ~80/20 v1/v2", func() (bool, string) {
		res, err := batchProbe(t, checkoutURL, 50, "", "")
		if err != nil {
			return false, err.Error()
		}
		v1, v2 := 0, 0
		for _, r := range res {
			if r.Code != 200 {
				return false, fmt.Sprintf("unexpected status %d", r.Code)
			}
			switch {
			case strings.Contains(r.Body, `"version":"v1"`):
				v1++
			case strings.Contains(r.Body, `"version":"v2"`):
				v2++
			}
		}
		if v1 >= 30 && v2 >= 2 && v1+v2 == 50 {
			return true, ""
		}
		return false, fmt.Sprintf("v1=%d v2=%d (want v1>=30 and v2>=2 out of 50)", v1, v2)
	})
}

func Test02_FaultInjectionAbort(t *testing.T) {
	const checkoutURL = "http://phoenix-checkout.phoenix.svc.cluster.local:8080/"
	waitUntil(t, 45*time.Second, 2*time.Second, "x-inject-fault: abort returns 503", func() (bool, string) {
		res, err := batchProbe(t, checkoutURL, 5, "x-inject-fault", "abort")
		if err != nil {
			return false, err.Error()
		}
		aborts := 0
		for _, r := range res {
			if r.Code == 503 {
				aborts++
			}
		}
		if aborts == 5 {
			return true, ""
		}
		return false, fmt.Sprintf("aborts=%d/5", aborts)
	})
}

func Test03_RetriesAndOutlierDetectionResilience(t *testing.T) {
	rawDR, err := kubectl(t, "-n", "phoenix", "get", "destinationrule", "phoenix-flaky", "-o", "json")
	if err != nil {
		t.Fatalf("DestinationRule/phoenix-flaky missing: %v", err)
	}
	var dr struct {
		Spec struct {
			TrafficPolicy struct {
				OutlierDetection struct {
					Consecutive5xxErrors int `json:"consecutive5xxErrors"`
				} `json:"outlierDetection"`
			} `json:"trafficPolicy"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(rawDR), &dr); err != nil {
		t.Fatalf("unmarshal DestinationRule/phoenix-flaky: %v", err)
	}
	if dr.Spec.TrafficPolicy.OutlierDetection.Consecutive5xxErrors < 1 {
		t.Fatalf("DestinationRule/phoenix-flaky outlierDetection.consecutive5xxErrors=%d (want >=1)",
			dr.Spec.TrafficPolicy.OutlierDetection.Consecutive5xxErrors)
	}

	rawVS, err := kubectl(t, "-n", "phoenix", "get", "virtualservice", "phoenix-flaky", "-o", "json")
	if err != nil {
		t.Fatalf("VirtualService/phoenix-flaky missing: %v", err)
	}
	var vs struct {
		Spec struct {
			HTTP []struct {
				Timeout string `json:"timeout"`
				Retries struct {
					Attempts int `json:"attempts"`
				} `json:"retries"`
			} `json:"http"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(rawVS), &vs); err != nil {
		t.Fatalf("unmarshal VirtualService/phoenix-flaky: %v", err)
	}
	if len(vs.Spec.HTTP) == 0 || vs.Spec.HTTP[0].Retries.Attempts < 2 || vs.Spec.HTTP[0].Timeout == "" {
		t.Fatalf("VirtualService/phoenix-flaky missing retries (>=2) or timeout")
	}

	const flakyURL = "http://phoenix-flaky.phoenix.svc.cluster.local:8080/"
	waitUntil(t, 45*time.Second, 2*time.Second, "15/15 requests to phoenix-flaky succeed via retries + outlier ejection", func() (bool, string) {
		res, err := batchProbe(t, flakyURL, 15, "", "")
		if err != nil {
			return false, err.Error()
		}
		okCount := 0
		for _, r := range res {
			if r.Code == 200 {
				okCount++
			}
		}
		if okCount == 15 {
			return true, ""
		}
		return false, fmt.Sprintf("ok=%d/15", okCount)
	})
}

func Test04_ExternalServiceEntry(t *testing.T) {
	if _, err := kubectl(t, "-n", "phoenix", "get", "serviceentry", "partner-ledger-external"); err != nil {
		t.Fatalf("ServiceEntry/partner-ledger-external missing: %v", err)
	}

	const partnerURL = "http://partner.ledger.external:8080/"
	waitUntil(t, 45*time.Second, 2*time.Second, "partner.ledger.external reachable via ServiceEntry", func() (bool, string) {
		res, err := batchProbe(t, partnerURL, 3, "", "")
		if err != nil {
			return false, err.Error()
		}
		for _, r := range res {
			if r.Code != 200 || !strings.Contains(r.Body, "ledger-clearing") {
				return false, fmt.Sprintf("code=%d body=%q", r.Code, r.Body)
			}
		}
		return true, ""
	})
}
