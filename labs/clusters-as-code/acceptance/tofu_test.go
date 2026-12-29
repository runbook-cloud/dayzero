package acceptance

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func workDir(t *testing.T) string {
	t.Helper()
	wd := os.Getenv("DAYZERO_WORK_DIR")
	if wd == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set")
	}
	return wd
}

func stateFile(t *testing.T) string {
	t.Helper()
	sd := os.Getenv("DAYZERO_STATE_DIR")
	if sd == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	return filepath.Join(sd, "tofu", "terraform.tfstate")
}

func kubeconfigPath(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func newClientset(t *testing.T) *kubernetes.Clientset {
	t.Helper()
	cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath(t))
	if err != nil {
		t.Fatalf("build kubeconfig: %v", err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("new clientset: %v", err)
	}
	return cs
}

func runTofu(t *testing.T, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("tofu", args...)
	cmd.Dir = workDir(t)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	t.Fatalf("exec tofu %v: %v\n%s", args, err, string(out))
	return "", -1
}

func Test01_TofuValidateAndUnitTests(t *testing.T) {
	if _, err := os.Stat(filepath.Join(workDir(t), "providers.tf")); err != nil {
		t.Fatalf("providers.tf missing in workspace: %v", err)
	}
	if out, code := runTofu(t, "validate", "-no-color"); code != 0 {
		t.Fatalf("tofu validate failed (exit %d):\n%s", code, out)
	}
	if out, code := runTofu(t, "test", "-no-color"); code != 0 {
		t.Fatalf("tofu test failed (exit %d):\n%s", code, out)
	}
}

func Test02_MultiTenantResourcesProvisioned(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	for _, tenant := range []string{"team-payments", "team-risk"} {
		ns, err := cs.CoreV1().Namespaces().Get(ctx, tenant, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("namespace %s missing: %v", tenant, err)
		}
		if ns.Labels["ledger.io/managed-by"] != "opentofu" {
			t.Errorf("namespace %s missing label ledger.io/managed-by=opentofu (got %v)", tenant, ns.Labels)
		}
		if _, err := cs.CoreV1().ResourceQuotas(tenant).Get(ctx, tenant+"-quota", metav1.GetOptions{}); err != nil {
			t.Errorf("ResourceQuota %s/%s-quota missing: %v", tenant, tenant, err)
		}
		if _, err := cs.CoreV1().LimitRanges(tenant).Get(ctx, tenant+"-limits", metav1.GetOptions{}); err != nil {
			t.Errorf("LimitRange %s/%s-limits missing: %v", tenant, tenant, err)
		}
		if _, err := cs.NetworkingV1().NetworkPolicies(tenant).Get(ctx, tenant+"-default-deny-ingress", metav1.GetOptions{}); err != nil {
			t.Errorf("NetworkPolicy %s/%s-default-deny-ingress missing: %v", tenant, tenant, err)
		}
		dep, err := cs.AppsV1().Deployments(tenant).Get(ctx, "phoenix-"+tenant, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("Deployment %s/phoenix-%s missing: %v", tenant, tenant, err)
		}
		if dep.Status.ReadyReplicas < 1 {
			t.Errorf("Deployment %s/phoenix-%s expected ReadyReplicas >= 1, got %d", tenant, tenant, dep.Status.ReadyReplicas)
		}
	}
}

func Test03_IdempotentPlanAndDriftRemediation(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()
	sf := stateFile(t)
	kc := kubeconfigPath(t)

	// 1. Clean state must report exit code 0 (no changes).
	out, code := runTofu(t, "plan", "-detailed-exitcode", "-input=false", "-no-color",
		"-state="+sf, "-var=kubeconfig_path="+kc)
	if code != 0 {
		t.Fatalf("expected idempotent tofu plan exit 0, got %d:\n%s", code, out)
	}

	// 2. Inject live drift by scaling Deployment/phoenix-team-payments to 2 replicas.
	dep, err := cs.AppsV1().Deployments("team-payments").Get(ctx, "phoenix-team-payments", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get phoenix-team-payments: %v", err)
	}
	two := int32(2)
	dep.Spec.Replicas = &two
	if _, err := cs.AppsV1().Deployments("team-payments").Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("inject drift on phoenix-team-payments: %v", err)
	}

	// 3. tofu plan -detailed-exitcode must detect drift (exit 2).
	out, code = runTofu(t, "plan", "-detailed-exitcode", "-input=false", "-no-color",
		"-state="+sf, "-var=kubeconfig_path="+kc)
	if code != 2 {
		t.Fatalf("expected tofu plan to detect drift with exit 2, got %d:\n%s", code, out)
	}

	// 4. tofu apply must reconcile drift back to 1 replica.
	out, code = runTofu(t, "apply", "-auto-approve", "-input=false", "-no-color",
		"-state="+sf, "-var=kubeconfig_path="+kc)
	if code != 0 {
		t.Fatalf("tofu apply drift remediation failed (exit %d):\n%s", code, out)
	}

	reconciled, err := cs.AppsV1().Deployments("team-payments").Get(ctx, "phoenix-team-payments", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get reconciled phoenix-team-payments: %v", err)
	}
	if reconciled.Spec.Replicas == nil || *reconciled.Spec.Replicas != 1 {
		t.Fatalf("expected replicas reconciled back to 1, got %v", reconciled.Spec.Replicas)
	}

	// 5. Re-plan must return exit 0 again.
	out, code = runTofu(t, "plan", "-detailed-exitcode", "-input=false", "-no-color",
		"-state="+sf, "-var=kubeconfig_path="+kc)
	if code != 0 {
		t.Fatalf("expected post-remediation tofu plan exit 0, got %d:\n%s", code, out)
	}
}
