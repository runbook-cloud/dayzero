package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const pythonImage = "docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"

func kubeconfigPath(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func clusterPrefix(t *testing.T) string {
	t.Helper()
	cp := os.Getenv("DAYZERO_CLUSTER_PREFIX")
	if cp == "" {
		t.Fatal("DAYZERO_CLUSTER_PREFIX is not set")
	}
	return cp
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

func Test01_MultiTenantIsolationRBACAndStorage(t *testing.T) {
	for _, ns := range []string{"team-payments", "team-risk"} {
		psa, err := kubectl(t, "", "get", "namespace", ns, "-o", `jsonpath={.metadata.labels.pod-security\.kubernetes\.io/enforce}`)
		if err != nil || psa != "restricted" {
			t.Fatalf("namespace %s missing pod-security.kubernetes.io/enforce=restricted: got %q err=%v", ns, psa, err)
		}
		if _, err := kubectl(t, "", "-n", ns, "get", "resourcequota", "tenant-quota"); err != nil {
			t.Fatalf("ResourceQuota/tenant-quota missing in %s: %v", ns, err)
		}
		if _, err := kubectl(t, "", "-n", ns, "get", "limitrange", "tenant-limits"); err != nil {
			t.Fatalf("LimitRange/tenant-limits missing in %s: %v", ns, err)
		}
		if _, err := kubectl(t, "", "-n", ns, "get", "role", "tenant-developer"); err != nil {
			t.Fatalf("Role/tenant-developer missing in %s: %v", ns, err)
		}
		if _, err := kubectl(t, "", "-n", ns, "get", "rolebinding", "tenant-developer-binding"); err != nil {
			t.Fatalf("RoleBinding/tenant-developer-binding missing in %s: %v", ns, err)
		}
	}

	// Verify PSA restricted blocks a privileged Pod in team-payments.
	privPod := fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: privileged-check
  namespace: team-payments
spec:
  containers:
    - name: bad
      image: %s
      securityContext:
        privileged: true
`, pythonImage)
	if _, err := kubectl(t, privPod, "create", "-f", "-"); err == nil {
		_, _ = kubectl(t, "", "-n", "team-payments", "delete", "pod", "privileged-check", "--ignore-not-found")
		t.Fatal("privileged pod was unexpectedly admitted into team-payments")
	}

	scMode, err := kubectl(t, "", "get", "storageclass", "ledger-fast", "-o", "jsonpath={.volumeBindingMode}:{.reclaimPolicy}")
	if err != nil || scMode != "WaitForFirstConsumer:Retain" {
		t.Fatalf("StorageClass/ledger-fast got %q (want WaitForFirstConsumer:Retain), err=%v", scMode, err)
	}
	if _, err := kubectl(t, "", "-n", "team-payments", "get", "pvc", "payments-data"); err != nil {
		t.Fatalf("PVC/payments-data missing in team-payments: %v", err)
	}
}

func Test02_SelfServiceCRDWithCELAndFluxGitOps(t *testing.T) {
	tier, err := kubectl(t, "", "-n", "team-payments", "get", "platformapp", "phoenix-checkout", "-o", "jsonpath={.spec.tier}:{.spec.replicas}")
	if err != nil || tier != "critical:2" {
		t.Fatalf("PlatformApp/phoenix-checkout got %q (want critical:2), err=%v", tier, err)
	}

	// Verify CEL validation rejects critical tier with replicas=1.
	invalidApp := `apiVersion: platform.ledger.io/v1alpha1
kind: PlatformApp
metadata:
  name: invalid-critical-app
  namespace: team-payments
spec:
  owner: team-payments
  tier: critical
  replicas: 1
`
	if _, err := kubectl(t, invalidApp, "create", "-f", "-"); err == nil {
		_, _ = kubectl(t, "", "-n", "team-payments", "delete", "platformapp", "invalid-critical-app", "--ignore-not-found")
		t.Fatal("invalid critical PlatformApp with replicas=1 was unexpectedly admitted")
	}

	// Verify Flux Kustomization/platform-baseline is resumed and reconciled.
	waitUntil(t, 90*time.Second, 3*time.Second, "Flux Kustomization/platform-baseline Ready and reconciled", func() (bool, string) {
		raw, err := kubectl(t, "", "-n", "flux-system", "get", "kustomization.kustomize.toolkit.fluxcd.io", "platform-baseline", "-o", "json")
		if err != nil {
			return false, err.Error()
		}
		var doc struct {
			Spec struct {
				Suspend bool `json:"suspend"`
			} `json:"spec"`
			Status struct {
				Conditions []struct {
					Type    string `json:"type"`
					Status  string `json:"status"`
					Message string `json:"message"`
				} `json:"conditions"`
			} `json:"status"`
		}
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return false, err.Error()
		}
		if doc.Spec.Suspend {
			return false, "Kustomization/platform-baseline is still suspended"
		}
		for _, c := range doc.Status.Conditions {
			if c.Type == "Ready" && c.Status == "True" {
				return true, ""
			}
		}
		return false, "Kustomization/platform-baseline not Ready yet"
	})

	marker, err := kubectl(t, "", "-n", "platform-ops", "get", "configmap", "platform-baseline-marker", "-o", "jsonpath={.data.reconciled-by}")
	if err != nil || marker != "flux" {
		t.Fatalf("ConfigMap/platform-baseline-marker reconciled-by=%q (want flux), err=%v", marker, err)
	}
}

func Test03_ScalingResilienceAndFinOpsDORAMetrics(t *testing.T) {
	hpaMax, err := kubectl(t, "", "-n", "platform-ops", "get", "hpa", "phoenix-billing-hpa", "-o", "jsonpath={.spec.maxReplicas}")
	if err != nil {
		t.Fatalf("HPA/phoenix-billing-hpa missing: %v", err)
	}
	maxVal, convErr := strconv.Atoi(hpaMax)
	if convErr != nil || maxVal < 4 {
		t.Fatalf("HPA/phoenix-billing-hpa maxReplicas=%q (want >=4)", hpaMax)
	}

	waitUntil(t, 45*time.Second, 2*time.Second, "PDB/phoenix-billing-pdb allows disruptions", func() (bool, string) {
		allowed, err := kubectl(t, "", "-n", "platform-ops", "get", "pdb", "phoenix-billing-pdb", "-o", "jsonpath={.status.disruptionsAllowed}")
		if err != nil {
			return false, err.Error()
		}
		n, err := strconv.Atoi(allowed)
		if err == nil && n >= 1 {
			return true, ""
		}
		return false, fmt.Sprintf("disruptionsAllowed=%q (want >=1)", allowed)
	})

	out, err := kubectl(t, "", "-n", "platform-ops", "exec", "deployment/platform-probe", "--",
		"python3", "-c",
		`import urllib.request; print(urllib.request.urlopen("http://wren-platform-metrics.platform-ops.svc.cluster.local:9100/metrics", timeout=3).read().decode())`)
	if err != nil {
		t.Fatalf("scrape wren-platform-metrics: %v", err)
	}
	for _, metric := range []string{
		"wren_tenant_monthly_cost_usd",
		"wren_dora_deployment_frequency_per_day",
		"wren_dora_lead_time_seconds",
		"wren_dora_change_failure_rate",
		"wren_dora_mttr_seconds",
	} {
		if !strings.Contains(out, metric) {
			t.Fatalf("metrics endpoint missing %q", metric)
		}
	}
}

func Test04_FivePlatformFaultsRemediatedAndAuditLogActive(t *testing.T) {
	// Faults 1, 2, 3: phoenix-billing has 2/2 Ready pods and responds 200 to platform-probe.
	waitUntil(t, 60*time.Second, 2*time.Second, "phoenix-billing 2/2 Ready and reachable from platform-probe", func() (bool, string) {
		ready, err := kubectl(t, "", "-n", "platform-ops", "get", "deployment", "phoenix-billing", "-o", "jsonpath={.status.readyReplicas}")
		if err != nil || ready != "2" {
			return false, fmt.Sprintf("readyReplicas=%q err=%v", ready, err)
		}
		body, err := kubectl(t, "", "-n", "platform-ops", "exec", "deployment/platform-probe", "--",
			"python3", "-c",
			`import urllib.request; print(urllib.request.urlopen("http://phoenix-billing.platform-ops.svc.cluster.local:8080/", timeout=3).read().decode())`)
		if err != nil {
			return false, err.Error()
		}
		if strings.Contains(body, `"mode":"production"`) {
			return true, ""
		}
		return false, fmt.Sprintf("unexpected body=%q", body)
	})

	// Verify Kubernetes API audit log captured mutations in tenant/platform namespaces.
	cmd := exec.Command("docker", "exec", clusterPrefix(t)+"-control-plane", "sh", "-c",
		"tail -n 200 /var/log/kubernetes/audit/audit.log")
	auditOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("read audit.log from control-plane: %v: %s", err, string(auditOut))
	}
	auditText := string(auditOut)
	if !strings.Contains(auditText, `"namespace":"team-payments"`) && !strings.Contains(auditText, `"namespace":"platform-ops"`) {
		t.Fatalf("audit.log did not contain expected tenant/platform audit records")
	}
}
