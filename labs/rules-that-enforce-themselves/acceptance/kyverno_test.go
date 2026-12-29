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
	pythonImage   = "docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
	kyvernoCLIImg = "reg.kyverno.io/kyverno/kyverno-cli:v1.20.0@sha256:bd2b8b7c9d550ecf04e0bacaf351adce2f82ce67fd3f291075edcee7f8ab4ab4"
)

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

func Test01_ValidateAndPolicyException(t *testing.T) {
	badPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: bad-pod-check
  namespace: phoenix
spec:
  restartPolicy: Never
  containers:
    - name: app
      image: %s
      command: ["python3", "-c", "import time; time.sleep(60)"]
`, pythonImage)

	// Wait briefly for ValidatingPolicy webhook to be active and reject bad-pod-check.
	waitUntil(t, 45*time.Second, 2*time.Second, "ValidatingPolicy denies non-compliant pod", func() (bool, string) {
		_, err := kubectl(t, badPod, "create", "-f", "-")
		if err != nil {
			return true, ""
		}
		_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "bad-pod-check", "--ignore-not-found")
		return false, "bad-pod-check was unexpectedly admitted"
	})

	goodPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: good-pod-check
  namespace: phoenix
  labels:
    app.kubernetes.io/part-of: phoenix
spec:
  restartPolicy: Never
  containers:
    - name: app
      image: %s
      command: ["python3", "-c", "import time; time.sleep(60)"]
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
`, pythonImage)
	t.Cleanup(func() {
		_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "good-pod-check", "--ignore-not-found")
	})
	_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "good-pod-check", "--ignore-not-found")
	if _, err := kubectl(t, goodPod, "create", "-f", "-"); err != nil {
		t.Fatalf("compliant pod rejected: %v", err)
	}

	legacyPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: phoenix-legacy-probe
  namespace: phoenix
spec:
  restartPolicy: Never
  containers:
    - name: app
      image: %s
      command: ["python3", "-c", "import time; time.sleep(60)"]
`, pythonImage)
	t.Cleanup(func() {
		_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "phoenix-legacy-probe", "--ignore-not-found")
	})
	_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "phoenix-legacy-probe", "--ignore-not-found")
	waitUntil(t, 30*time.Second, 2*time.Second, "PolicyException admits phoenix-legacy-probe", func() (bool, string) {
		if _, err := kubectl(t, legacyPod, "create", "-f", "-"); err != nil {
			return false, err.Error()
		}
		return true, ""
	})
}

func Test02_MutatingPolicyInjectsDefaults(t *testing.T) {
	mutatedPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: mutate-pod-check
  namespace: phoenix
  labels:
    app.kubernetes.io/part-of: phoenix
spec:
  restartPolicy: Never
  containers:
    - name: app
      image: %s
      command: ["python3", "-c", "import time; time.sleep(60)"]
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
`, pythonImage)
	t.Cleanup(func() {
		_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "mutate-pod-check", "--ignore-not-found")
	})
	_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "mutate-pod-check", "--ignore-not-found")
	if _, err := kubectl(t, mutatedPod, "create", "-f", "-"); err != nil {
		t.Fatalf("create mutate-pod-check: %v", err)
	}

	raw, err := kubectl(t, "", "-n", "phoenix", "get", "pod", "mutate-pod-check", "-o", "json")
	if err != nil {
		t.Fatalf("get mutate-pod-check: %v", err)
	}
	var pod struct {
		Metadata struct {
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
		Spec struct {
			AutomountServiceAccountToken *bool `json:"automountServiceAccountToken"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(raw), &pod); err != nil {
		t.Fatalf("unmarshal pod: %v", err)
	}
	if pod.Metadata.Labels["ledger.io/managed-by"] != "kyverno" {
		t.Fatalf("missing mutated label ledger.io/managed-by=kyverno (got %q)", pod.Metadata.Labels["ledger.io/managed-by"])
	}
	if pod.Spec.AutomountServiceAccountToken == nil || *pod.Spec.AutomountServiceAccountToken {
		t.Fatalf("automountServiceAccountToken was not mutated to false")
	}
}

func Test03_GeneratingPolicyCreatesDefaultDenyNetworkPolicy(t *testing.T) {
	const nsName = "phoenix-tenant-check"
	nsYAML := fmt.Sprintf(`apiVersion: v1
kind: Namespace
metadata:
  name: %s
  labels:
    ledger.io/tenant: "true"
`, nsName)
	t.Cleanup(func() {
		_, _ = kubectl(t, "", "delete", "namespace", nsName, "--ignore-not-found", "--wait=false")
	})
	_, _ = kubectl(t, "", "delete", "namespace", nsName, "--ignore-not-found")

	if _, err := kubectl(t, nsYAML, "create", "-f", "-"); err != nil {
		t.Fatalf("create tenant namespace: %v", err)
	}

	waitUntil(t, 45*time.Second, 2*time.Second, "default-deny-ingress NetworkPolicy generated in "+nsName, func() (bool, string) {
		out, err := kubectl(t, "", "-n", nsName, "get", "networkpolicy", "default-deny-ingress", "-o", "jsonpath={.spec.policyTypes[0]}")
		if err != nil {
			return false, err.Error()
		}
		if out == "Ingress" {
			return true, ""
		}
		return false, fmt.Sprintf("policyTypes[0]=%q", out)
	})
}

func Test04_CleanupPolicyReportAndCLITests(t *testing.T) {
	if _, err := kubectl(t, "", "get", "deletingpolicy", "cleanup-ephemeral-debug-pods"); err != nil {
		t.Fatalf("DeletingPolicy/cleanup-ephemeral-debug-pods missing: %v", err)
	}

	// Ensure a compliant pod exists so reports-controller emits a PolicyReport in phoenix.
	reportPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: report-pod-check
  namespace: phoenix
  labels:
    app.kubernetes.io/part-of: phoenix
spec:
  restartPolicy: Never
  containers:
    - name: app
      image: %s
      command: ["python3", "-c", "import time; time.sleep(60)"]
      securityContext:
        runAsNonRoot: true
        runAsUser: 1000
`, pythonImage)
	t.Cleanup(func() {
		_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "report-pod-check", "--ignore-not-found")
	})
	_, _ = kubectl(t, "", "-n", "phoenix", "delete", "pod", "report-pod-check", "--ignore-not-found")
	_, _ = kubectl(t, reportPod, "create", "-f", "-")

	waitUntil(t, 60*time.Second, 3*time.Second, "PolicyReport generated in phoenix", func() (bool, string) {
		out, err := kubectl(t, "", "-n", "phoenix", "get", "policyreports.wgpolicyk8s.io", "-o", "name")
		if err != nil {
			return false, err.Error()
		}
		if strings.TrimSpace(out) != "" {
			return true, ""
		}
		return false, "no PolicyReports yet"
	})

	// Run offline kyverno test suite inside pinned kyverno-cli container using docker cp
	// (avoids host bind-mount path restrictions on macOS Colima).
	workDir := workDirPath(t)
	if _, err := os.Stat(filepath.Join(workDir, "cli-tests", "kyverno-test.yaml")); err != nil {
		t.Fatalf("cli-tests/kyverno-test.yaml missing: %v", err)
	}

	createCmd := exec.Command("docker", "create", kyvernoCLIImg, "test", "/work/cli-tests")
	var createErr bytes.Buffer
	createCmd.Stderr = &createErr
	cidOut, err := createCmd.Output()
	if err != nil {
		t.Fatalf("docker create kyverno-cli: %v: %s", err, strings.TrimSpace(createErr.String()))
	}
	cid := strings.TrimSpace(string(cidOut))
	t.Cleanup(func() {
		_ = exec.Command("docker", "rm", "-f", cid).Run()
	})

	cpCmd := exec.Command("docker", "cp", workDir, cid+":/work")
	if out, err := cpCmd.CombinedOutput(); err != nil {
		t.Fatalf("docker cp workDir: %v: %s", err, string(out))
	}

	startCmd := exec.Command("docker", "start", "-a", cid)
	testOut, err := startCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("kyverno test failed: %v\n%s", err, string(testOut))
	}
	if !strings.Contains(string(testOut), "0 tests failed") || strings.Contains(string(testOut), "Excluded") {
		t.Fatalf("kyverno test output did not pass cleanly without exclusions:\n%s", string(testOut))
	}
}
