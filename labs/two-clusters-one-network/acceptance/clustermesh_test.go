package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func eastKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func westKubeconfig(t *testing.T) string {
	t.Helper()
	sd := os.Getenv("DAYZERO_STATE_DIR")
	if sd == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	return filepath.Join(sd, "west.kubeconfig")
}

func kubectlWith(kc string, args ...string) (string, error) {
	full := append([]string{"--kubeconfig", kc}, args...)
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
import json, sys, urllib.request
url = sys.argv[1]
count = int(sys.argv[2])
results = []
for _ in range(count):
    req = urllib.request.Request(url, headers={"Connection": "close"})
    try:
        with urllib.request.urlopen(req, timeout=3) as resp:
            results.append({"code": resp.status, "body": resp.read().decode("utf-8", "replace")})
    except Exception as e:
        results.append({"code": 0, "body": str(e)})
print(json.dumps(results))
`

type probeResult struct {
	Code int    `json:"code"`
	Body string `json:"body"`
}

func batchProbe(kc, url string, count int) ([]probeResult, error) {
	out, err := kubectlWith(kc,
		"-n", "phoenix", "exec", "-c", "caller", "deployment/phoenix-caller", "--",
		"python3", "-c", batchProbePy, url, fmt.Sprintf("%d", count),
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

func Test01_ClusterMeshConnected(t *testing.T) {
	eastKC := eastKubeconfig(t)
	westKC := westKubeconfig(t)

	waitUntil(t, 60*time.Second, 2*time.Second, "east sees west ready in Cluster Mesh", func() (bool, string) {
		out, err := kubectlWith(eastKC, "-n", "kube-system", "exec", "ds/cilium", "--", "cilium-dbg", "status", "--all-clusters")
		if err != nil {
			return false, err.Error()
		}
		if strings.Contains(out, "west: ready") {
			return true, ""
		}
		return false, out
	})

	waitUntil(t, 60*time.Second, 2*time.Second, "west sees east ready in Cluster Mesh", func() (bool, string) {
		out, err := kubectlWith(westKC, "-n", "kube-system", "exec", "ds/cilium", "--", "cilium-dbg", "status", "--all-clusters")
		if err != nil {
			return false, err.Error()
		}
		if strings.Contains(out, "east: ready") {
			return true, ""
		}
		return false, out
	})
}

func Test02_GlobalServiceLoadBalancesAcrossClusters(t *testing.T) {
	eastKC := eastKubeconfig(t)
	westKC := westKubeconfig(t)

	for name, kc := range map[string]string{"east": eastKC, "west": westKC} {
		g, err := kubectlWith(kc, "-n", "phoenix", "get", "service", "phoenix-payments",
			"-o", `jsonpath={.metadata.annotations.service\.cilium\.io/global}`)
		if err != nil || g != "true" {
			t.Fatalf("%s Service/phoenix-payments missing service.cilium.io/global=true: got %q err=%v", name, g, err)
		}
		s, err := kubectlWith(kc, "-n", "phoenix", "get", "service", "phoenix-payments",
			"-o", `jsonpath={.metadata.annotations.service\.cilium\.io/shared}`)
		if err != nil || s != "true" {
			t.Fatalf("%s Service/phoenix-payments missing service.cilium.io/shared=true: got %q err=%v", name, s, err)
		}
	}

	const svcURL = "http://phoenix-payments.phoenix.svc.cluster.local:8080/"
	waitUntil(t, 60*time.Second, 2*time.Second, "phoenix-payments balances across east and west", func() (bool, string) {
		res, err := batchProbe(eastKC, svcURL, 30)
		if err != nil {
			return false, err.Error()
		}
		eastHits, westHits := 0, 0
		for _, r := range res {
			if r.Code != 200 {
				return false, fmt.Sprintf("non-200 status %d body=%q", r.Code, r.Body)
			}
			switch {
			case strings.Contains(r.Body, `"cluster":"east"`):
				eastHits++
			case strings.Contains(r.Body, `"cluster":"west"`):
				westHits++
			}
		}
		if eastHits > 0 && westHits > 0 {
			return true, ""
		}
		return false, fmt.Sprintf("eastHits=%d westHits=%d (want both > 0)", eastHits, westHits)
	})
}

func Test03_CrossClusterFailoverWhenLocalScaledToZero(t *testing.T) {
	eastKC := eastKubeconfig(t)

	if _, err := kubectlWith(eastKC, "-n", "phoenix", "scale", "deployment/phoenix-payments", "--replicas=0"); err != nil {
		t.Fatalf("scale east phoenix-payments to 0: %v", err)
	}
	t.Cleanup(func() {
		_, _ = kubectlWith(eastKC, "-n", "phoenix", "scale", "deployment/phoenix-payments", "--replicas=1")
		_, _ = kubectlWith(eastKC, "-n", "phoenix", "rollout", "status", "deployment/phoenix-payments", "--timeout=60s")
	})

	const svcURL = "http://phoenix-payments.phoenix.svc.cluster.local:8080/"
	waitUntil(t, 60*time.Second, 2*time.Second, "east fails over 10/10 requests to west", func() (bool, string) {
		res, err := batchProbe(eastKC, svcURL, 10)
		if err != nil {
			return false, err.Error()
		}
		westHits := 0
		for _, r := range res {
			if r.Code == 200 && strings.Contains(r.Body, `"cluster":"west"`) {
				westHits++
			}
		}
		if westHits == 10 {
			return true, ""
		}
		return false, fmt.Sprintf("westHits=%d/10", westHits)
	})
}

func Test04_BGPControlPlaneAndEgressGatewayConfigured(t *testing.T) {
	eastKC := eastKubeconfig(t)

	rawBGP, err := kubectlWith(eastKC, "get", "ciliumbgpclusterconfig", "phoenix-bgp-east", "-o", "json")
	if err != nil {
		t.Fatalf("CiliumBGPClusterConfig/phoenix-bgp-east missing: %v", err)
	}
	var bgp struct {
		Spec struct {
			BGPInstances []struct {
				LocalASN int `json:"localASN"`
				Peers    []struct {
					PeerASN int `json:"peerASN"`
				} `json:"peers"`
			} `json:"bgpInstances"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(rawBGP), &bgp); err != nil {
		t.Fatalf("unmarshal CiliumBGPClusterConfig: %v", err)
	}
	if len(bgp.Spec.BGPInstances) == 0 || bgp.Spec.BGPInstances[0].LocalASN != 64512 ||
		len(bgp.Spec.BGPInstances[0].Peers) == 0 || bgp.Spec.BGPInstances[0].Peers[0].PeerASN != 64500 {
		t.Fatalf("unexpected BGP config: %+v", bgp.Spec)
	}

	if _, err := kubectlWith(eastKC, "get", "ciliumbgppeerconfig", "phoenix-tor-peer"); err != nil {
		t.Fatalf("CiliumBGPPeerConfig/phoenix-tor-peer missing: %v", err)
	}
	advType, err := kubectlWith(eastKC, "get", "ciliumbgpadvertisement", "phoenix-pod-cidr-adv",
		"-o", "jsonpath={.spec.advertisements[0].advertisementType}")
	if err != nil || advType != "PodCIDR" {
		t.Fatalf("CiliumBGPAdvertisement/phoenix-pod-cidr-adv advertisementType=%q (want PodCIDR), err=%v", advType, err)
	}

	egressCIDR, err := kubectlWith(eastKC, "get", "ciliumegressgatewaypolicy", "phoenix-egress-east",
		"-o", "jsonpath={.spec.destinationCIDRs[0]}")
	if err != nil || egressCIDR != "203.0.113.0/24" {
		t.Fatalf("CiliumEgressGatewayPolicy/phoenix-egress-east destinationCIDRs[0]=%q (want 203.0.113.0/24), err=%v", egressCIDR, err)
	}
}
