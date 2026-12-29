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

const (
	pythonImage = "docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
	opaImage    = "docker.io/openpolicyagent/opa:1.23.3@sha256:012b67c82077e3cefb3e461a619d76f02edc1ecac8bb6c5eb1488946ecf92b74"
)

func activeRound() string {
	if r := os.Getenv("DAYZERO_ROUND"); r != "" {
		return r
	}
	if r := os.Getenv("ROUND"); r != "" {
		return r
	}
	return "1"
}

func kubeconfigPath(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func workDirPath(t *testing.T) string {
	t.Helper()
	wd := os.Getenv("DAYZERO_WORK_DIR")
	if wd == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set")
	}
	return wd
}

func kubectl(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	full := append([]string{"--kubeconfig", kubeconfigPath(t)}, args...)
	cmd := exec.Command("kubectl", full...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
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

func TestRound1_GatekeeperAdmission(t *testing.T) {
	if activeRound() != "1" {
		t.Skip("skipping Round 1 test during Round 2")
	}

	if _, err := kubectl(t, "", "get", "constrainttemplate", "k8sledgerlabels"); err != nil {
		t.Fatalf("ConstraintTemplate/k8sledgerlabels missing: %v", err)
	}
	if _, err := kubectl(t, "", "get", "k8sledgerlabels", "require-ledger-owner"); err != nil {
		t.Fatalf("Constraint/require-ledger-owner missing: %v", err)
	}

	badPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: gk-bad-pod
  namespace: phoenix
spec:
  restartPolicy: Never
  containers:
    - name: app
      image: %s
      command: ["python3", "-c", "import time; time.sleep(30)"]
`, pythonImage)

	waitUntil(t, 45*time.Second, 2*time.Second, "Gatekeeper rejects Pod without ledger.io/owner", func() (bool, string) {
		_, err := kubectl(t, badPod, "create", "-f", "-")
		if err != nil {
			return true, ""
		}
		_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "gk-bad-pod", "--ignore-not-found")
		return false, "gk-bad-pod was unexpectedly admitted"
	})

	goodPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: gk-good-pod
  namespace: phoenix
  labels:
    ledger.io/owner: platform-eng
spec:
  restartPolicy: Never
  containers:
    - name: app
      image: %s
      command: ["python3", "-c", "import time; time.sleep(30)"]
`, pythonImage)
	t.Cleanup(func() {
		_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "gk-good-pod", "--ignore-not-found")
	})
	_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "gk-good-pod", "--ignore-not-found")
	if _, err := kubectl(t, goodPod, "create", "-f", "-"); err != nil {
		t.Fatalf("compliant pod rejected by Gatekeeper: %v", err)
	}
}

func TestRound1_StandaloneOPARegoTests(t *testing.T) {
	if activeRound() != "1" {
		t.Skip("skipping Round 1 test during Round 2")
	}

	opaDir := filepath.Join(workDirPath(t), "round1", "opa")
	if _, err := os.Stat(filepath.Join(opaDir, "policy_test.rego")); err != nil {
		t.Fatalf("round1/opa/policy_test.rego missing: %v", err)
	}

	createCmd := exec.Command("docker", "create", opaImage, "test", "-v", "/work")
	var createErr bytes.Buffer
	createCmd.Stderr = &createErr
	cidOut, err := createCmd.Output()
	if err != nil {
		t.Fatalf("docker create opa: %v: %s", err, strings.TrimSpace(createErr.String()))
	}
	cid := strings.TrimSpace(string(cidOut))
	t.Cleanup(func() {
		_ = exec.Command("docker", "rm", "-f", cid).Run()
	})

	if out, err := exec.Command("docker", "cp", opaDir, cid+":/work").CombinedOutput(); err != nil {
		t.Fatalf("docker cp opa dir: %v: %s", err, string(out))
	}

	testOut, err := exec.Command("docker", "start", "-a", cid).CombinedOutput()
	if err != nil {
		t.Fatalf("opa test failed: %v\n%s", err, string(testOut))
	}
	if !strings.Contains(string(testOut), "PASS:") {
		t.Fatalf("opa test output missing PASS summary:\n%s", string(testOut))
	}
}

func TestRound1_TektonPipelineRunSucceeds(t *testing.T) {
	if activeRound() != "1" {
		t.Skip("skipping Round 1 test during Round 2")
	}

	waitUntil(t, 120*time.Second, 3*time.Second, "Tekton PipelineRun/phoenix-ci-run Succeeded", func() (bool, string) {
		raw, err := kubectl(t, "", "-n", "phoenix", "get", "pipelinerun", "phoenix-ci-run", "-o", "json")
		if err != nil {
			return false, err.Error()
		}
		var pr struct {
			Status struct {
				Conditions []struct {
					Type    string `json:"type"`
					Status  string `json:"status"`
					Message string `json:"message"`
				} `json:"conditions"`
				Results []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"results"`
			} `json:"status"`
		}
		if err := json.Unmarshal([]byte(raw), &pr); err != nil {
			return false, err.Error()
		}
		for _, c := range pr.Status.Conditions {
			if c.Type == "Succeeded" {
				if c.Status == "True" {
					for _, r := range pr.Status.Results {
						if r.Name == "status" && strings.TrimSpace(r.Value) == "verified" {
							return true, ""
						}
					}
					return false, fmt.Sprintf("Succeeded=True but missing status=verified result (%+v)", pr.Status.Results)
				}
				return false, fmt.Sprintf("Succeeded=%s msg=%q", c.Status, c.Message)
			}
		}
		return false, "no Succeeded condition yet"
	})
}

func TestRound2_StrictMTLSAndFlaggerCanaryPromotion(t *testing.T) {
	if activeRound() != "2" {
		t.Skip("skipping Round 2 test during Round 1")
	}

	mode, err := kubectl(t, "", "-n", "phoenix", "get", "peerauthentication", "default", "-o", "jsonpath={.spec.mtls.mode}")
	if err != nil || mode != "STRICT" {
		t.Fatalf("PeerAuthentication/default mtls.mode=%q (want STRICT), err=%v", mode, err)
	}

	if _, err := kubectl(t, "", "-n", "phoenix", "get", "metrictemplate", "prometheus-up"); err != nil {
		t.Fatalf("MetricTemplate/prometheus-up missing: %v", err)
	}

	// Wait for Flagger Canary to initialize phoenix-api-primary and Istio VirtualService.
	waitUntil(t, 120*time.Second, 3*time.Second, "Flagger Canary/phoenix-api Initialized or Succeeded", func() (bool, string) {
		phase, err := kubectl(t, "", "-n", "phoenix", "get", "canary", "phoenix-api", "-o", "jsonpath={.status.phase}")
		if err != nil {
			return false, err.Error()
		}
		if phase == "Initialized" || phase == "Succeeded" {
			return true, ""
		}
		return false, fmt.Sprintf("phase=%q", phase)
	})

	if _, err := kubectl(t, "", "-n", "phoenix", "get", "deployment", "phoenix-api-primary"); err != nil {
		t.Fatalf("Flagger did not create Deployment/phoenix-api-primary: %v", err)
	}
	if _, err := kubectl(t, "", "-n", "phoenix", "get", "virtualservice", "phoenix-api"); err != nil {
		t.Fatalf("Flagger did not create Istio VirtualService/phoenix-api: %v", err)
	}

	// Trigger a canary rollout by bumping APP_VERSION to v2 and wait for Flagger to promote to Succeeded.
	if _, err := kubectl(t, "", "-n", "phoenix", "set", "env", "deployment/phoenix-api", "APP_VERSION=v2"); err != nil {
		t.Fatalf("trigger canary rollout: %v", err)
	}

	waitUntil(t, 180*time.Second, 5*time.Second, "Flagger Canary/phoenix-api promotes v2 to Succeeded", func() (bool, string) {
		phase, err := kubectl(t, "", "-n", "phoenix", "get", "canary", "phoenix-api", "-o", "jsonpath={.status.phase}")
		if err != nil {
			return false, err.Error()
		}
		ver, _ := kubectl(t, "", "-n", "phoenix", "get", "deployment", "phoenix-api-primary",
			"-o", "jsonpath={.spec.template.spec.containers[0].env[0].value}")
		if phase == "Succeeded" && ver == "v2" {
			return true, ""
		}
		return false, fmt.Sprintf("phase=%q primary_APP_VERSION=%q", phase, ver)
	})
}
