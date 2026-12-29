package acceptance

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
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

const probePy = `
import sys, urllib.request, urllib.error
method, url = sys.argv[1], sys.argv[2]
req = urllib.request.Request(url, method=method, headers={"Connection": "close"})
try:
    with urllib.request.urlopen(req, timeout=2) as resp:
        print(f"STATUS:{resp.status}")
except urllib.error.HTTPError as e:
    print(f"STATUS:{e.code}")
except Exception as e:
    print(f"ERR:{type(e).__name__}:{e}")
`

func httpProbe(t *testing.T, deploy, container, method, url string) (status int, errText string, err error) {
	t.Helper()
	out, err := kubectl(t,
		"-n", "phoenix", "exec", "-c", container, "deployment/"+deploy, "--",
		"python3", "-c", probePy, method, url,
	)
	if err != nil {
		return 0, "", err
	}
	if strings.HasPrefix(out, "STATUS:") {
		code, convErr := strconv.Atoi(strings.TrimPrefix(out, "STATUS:"))
		if convErr != nil {
			return 0, "", fmt.Errorf("parse status %q: %w", out, convErr)
		}
		return code, "", nil
	}
	if strings.HasPrefix(out, "ERR:") {
		return 0, strings.TrimPrefix(out, "ERR:"), nil
	}
	return 0, "", fmt.Errorf("unexpected probe output: %q", out)
}

func Test01_CiliumAndHubbleHealthy(t *testing.T) {
	out, err := kubectl(t, "-n", "kube-system", "exec", "ds/cilium", "--", "cilium-dbg", "status", "--brief")
	if err != nil || !strings.Contains(out, "OK") {
		t.Fatalf("cilium-dbg status not OK: out=%q err=%v", out, err)
	}

	hOut, err := kubectl(t, "-n", "kube-system", "exec", "ds/cilium", "--",
		"hubble", "status", "--server", "unix:///var/run/cilium/hubble.sock")
	if err != nil || !strings.Contains(hOut, "Ok") {
		t.Fatalf("hubble status not Ok: out=%q err=%v", hOut, err)
	}
}

func Test02_L3L4IdentityPolicyBlocksRogueAndAllowsCheckout(t *testing.T) {
	if _, err := kubectl(t, "-n", "phoenix", "get", "ciliumnetworkpolicy", "phoenix-ledger-policy"); err != nil {
		t.Fatalf("CiliumNetworkPolicy/phoenix-ledger-policy missing: %v", err)
	}

	const healthURL = "http://phoenix-ledger.phoenix.svc.cluster.local:8080/healthz"

	waitUntil(t, 45*time.Second, 2*time.Second, "phoenix-rogue blocked at L3/L4", func() (bool, string) {
		code, errText, err := httpProbe(t, "phoenix-rogue", "rogue", "GET", healthURL)
		if err != nil {
			return false, err.Error()
		}
		if code == 200 {
			return false, "phoenix-rogue unexpectedly received HTTP 200"
		}
		if errText != "" || code >= 400 {
			return true, ""
		}
		return false, fmt.Sprintf("code=%d err=%q", code, errText)
	})

	waitUntil(t, 45*time.Second, 2*time.Second, "phoenix-checkout GET /healthz allowed 200", func() (bool, string) {
		code, errText, err := httpProbe(t, "phoenix-checkout", "checkout", "GET", healthURL)
		if err != nil {
			return false, err.Error()
		}
		if code == 200 {
			return true, ""
		}
		return false, fmt.Sprintf("code=%d err=%q", code, errText)
	})
}

func Test03_L7HTTPPolicyEnforcesMethodAndPath(t *testing.T) {
	const base = "http://phoenix-ledger.phoenix.svc.cluster.local:8080"
	cases := []struct {
		name     string
		method   string
		path     string
		wantCode int
	}{
		{name: "GET /healthz allowed 200", method: "GET", path: "/healthz", wantCode: 200},
		{name: "POST /entries allowed 200", method: "POST", path: "/entries", wantCode: 200},
		{name: "DELETE /entries denied 403", method: "DELETE", path: "/entries", wantCode: 403},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			waitUntil(t, 45*time.Second, 2*time.Second, tc.name, func() (bool, string) {
				code, errText, err := httpProbe(t, "phoenix-checkout", "checkout", tc.method, base+tc.path)
				if err != nil {
					return false, err.Error()
				}
				if code == tc.wantCode {
					return true, ""
				}
				return false, fmt.Sprintf("got code=%d err=%q want=%d", code, errText, tc.wantCode)
			})
		})
	}
}

func Test04_HubbleObservesForwardedAndDroppedFlows(t *testing.T) {
	const base = "http://phoenix-ledger.phoenix.svc.cluster.local:8080"
	_, _, _ = httpProbe(t, "phoenix-checkout", "checkout", "POST", base+"/entries")
	_, _, _ = httpProbe(t, "phoenix-checkout", "checkout", "DELETE", base+"/entries")
	_, _, _ = httpProbe(t, "phoenix-rogue", "rogue", "GET", base+"/healthz")

	waitUntil(t, 30*time.Second, 2*time.Second, "Hubble records both FORWARDED and DROPPED flows in phoenix", func() (bool, string) {
		out, err := kubectl(t, "-n", "kube-system", "exec", "ds/cilium", "--",
			"hubble", "observe", "--server", "unix:///var/run/cilium/hubble.sock",
			"--namespace", "phoenix", "--last", "100", "-o", "json")
		if err != nil {
			return false, err.Error()
		}
		hasForwarded := strings.Contains(out, `"verdict":"FORWARDED"`)
		hasDropped := strings.Contains(out, `"verdict":"DROPPED"`)
		if hasForwarded && hasDropped {
			return true, ""
		}
		return false, fmt.Sprintf("hasForwarded=%v hasDropped=%v", hasForwarded, hasDropped)
	})
}
