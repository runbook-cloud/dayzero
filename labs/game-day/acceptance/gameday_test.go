package acceptance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

var podChaosGVR = schema.GroupVersionResource{
	Group:    "chaos-mesh.org",
	Version:  "v1alpha1",
	Resource: "podchaos",
}

func kubeconfigPath(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func newClients(t *testing.T) (*kubernetes.Clientset, dynamic.Interface) {
	t.Helper()
	cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath(t))
	if err != nil {
		t.Fatalf("build kubeconfig: %v", err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("new clientset: %v", err)
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("new dynamic client: %v", err)
	}
	return cs, dyn
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, fn func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := fn()
		if err == nil && ok {
			return
		}
		lastErr = err
		time.Sleep(1 * time.Second)
	}
	t.Fatalf("timed out after %s waiting for %s (last error: %v)", timeout, desc, lastErr)
}

func probeCheckout(t *testing.T, count int) (int, string) {
	t.Helper()
	py := fmt.Sprintf(`
import time, urllib.request
ok = 0
for _ in range(%d):
    try:
        with urllib.request.urlopen("http://phoenix-payments.phoenix.svc.cluster.local:8080/checkout", timeout=2.0) as r:
            if r.status == 200 and b"checkout-ok" in r.read():
                ok += 1
    except Exception:
        pass
    time.sleep(0.25)
print(ok)
`, count)
	cmd := exec.Command("kubectl", "--kubeconfig", kubeconfigPath(t), "-n", "phoenix",
		"exec", "deploy/wren-probe", "--", "python3", "-c", py)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("probe checkout via wren-probe: %v (%s)", err, string(out))
	}
	s := strings.TrimSpace(string(out))
	var ok int
	if _, err := fmt.Sscanf(s, "%d", &ok); err != nil {
		t.Fatalf("parse probe count %q: %v", s, err)
	}
	return ok, s
}

func Test01_ChaosMeshReadyAndFaultsRemediated(t *testing.T) {
	cs, _ := newClients(t)
	ctx := context.Background()

	cm, err := cs.AppsV1().Deployments("chaos-mesh").Get(ctx, "chaos-controller-manager", metav1.GetOptions{})
	if err != nil || cm.Status.ReadyReplicas < 1 {
		t.Fatalf("chaos-controller-manager not ready: err=%v ready=%d", err, cm.Status.ReadyReplicas)
	}
	cd, err := cs.AppsV1().DaemonSets("chaos-mesh").Get(ctx, "chaos-daemon", metav1.GetOptions{})
	if err != nil || cd.Status.NumberReady < 1 {
		t.Fatalf("chaos-daemon not ready: err=%v ready=%d", err, cd.Status.NumberReady)
	}

	// Verify phoenix-ledger Service has >= 2 ready endpoints via EndpointSlices.
	slices, err := cs.DiscoveryV1().EndpointSlices("phoenix").List(ctx, metav1.ListOptions{
		LabelSelector: "kubernetes.io/service-name=phoenix-ledger",
	})
	if err != nil {
		t.Fatalf("list phoenix-ledger EndpointSlices: %v", err)
	}
	readyEndpoints := 0
	for _, s := range slices.Items {
		for _, ep := range s.Endpoints {
			if ep.Conditions.Ready != nil && *ep.Conditions.Ready {
				readyEndpoints++
			}
		}
	}
	if readyEndpoints < 2 {
		t.Fatalf("expected phoenix-ledger Service to have >= 2 ready endpoints, got %d", readyEndpoints)
	}

	// Verify phoenix-payments has >= 3 ready replicas and both readinessProbe and livenessProbe.
	pay, err := cs.AppsV1().Deployments("phoenix").Get(ctx, "phoenix-payments", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get deployment/phoenix-payments: %v", err)
	}
	if pay.Status.ReadyReplicas < 3 {
		t.Fatalf("expected phoenix-payments ReadyReplicas >= 3, got %d", pay.Status.ReadyReplicas)
	}
	if len(pay.Spec.Template.Spec.Containers) == 0 ||
		pay.Spec.Template.Spec.Containers[0].ReadinessProbe == nil ||
		pay.Spec.Template.Spec.Containers[0].LivenessProbe == nil {
		t.Fatalf("expected phoenix-payments container to define both readinessProbe and livenessProbe")
	}

	// Verify PodDisruptionBudgets exist with required minAvailable.
	payPDB, err := cs.PolicyV1().PodDisruptionBudgets("phoenix").Get(ctx, "phoenix-payments-pdb", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("PodDisruptionBudget phoenix-payments-pdb missing: %v", err)
	}
	if payPDB.Spec.MinAvailable == nil || payPDB.Spec.MinAvailable.IntVal < 2 {
		t.Fatalf("expected phoenix-payments-pdb minAvailable >= 2, got %v", payPDB.Spec.MinAvailable)
	}

	ledPDB, err := cs.PolicyV1().PodDisruptionBudgets("phoenix").Get(ctx, "phoenix-ledger-pdb", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("PodDisruptionBudget phoenix-ledger-pdb missing: %v", err)
	}
	if ledPDB.Spec.MinAvailable == nil || ledPDB.Spec.MinAvailable.IntVal < 1 {
		t.Fatalf("expected phoenix-ledger-pdb minAvailable >= 1, got %v", ledPDB.Spec.MinAvailable)
	}

	// Verify end-to-end /checkout succeeds.
	ok, _ := probeCheckout(t, 5)
	if ok < 5 {
		t.Fatalf("expected 5/5 checkout probes to succeed after remediation, got %d/5", ok)
	}
}

func Test02_SurvivesChaosMeshPodKill(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	dep, err := cs.AppsV1().Deployments("phoenix").Get(ctx, "phoenix-payments", metav1.GetOptions{})
	if err != nil || dep.Spec.Replicas == nil || *dep.Spec.Replicas < 3 {
		t.Fatalf("expected deployment/phoenix-payments spec.replicas >= 3 before chaos, err=%v", err)
	}

	// Wait for any terminating pods from a recent rollout to disappear before recording baseline UIDs.
	beforeUIDs := make(map[string]bool)
	waitUntil(t, 45*time.Second, "exactly >= 3 active Ready phoenix-payments pods with none terminating", func() (bool, error) {
		pods, err := cs.CoreV1().Pods("phoenix").List(ctx, metav1.ListOptions{LabelSelector: "app=phoenix-payments"})
		if err != nil {
			return false, err
		}
		if len(pods.Items) < 3 {
			return false, fmt.Errorf("only %d pods", len(pods.Items))
		}
		beforeUIDs = make(map[string]bool, len(pods.Items))
		for _, p := range pods.Items {
			if p.DeletionTimestamp != nil {
				return false, fmt.Errorf("pod %s still terminating", p.Name)
			}
			ready := false
			for _, c := range p.Status.Conditions {
				if c.Type == "Ready" && c.Status == "True" {
					ready = true
				}
			}
			if !ready {
				return false, fmt.Errorf("pod %s not ready", p.Name)
			}
			beforeUIDs[string(p.UID)] = true
		}
		return true, nil
	})

	chaosName := "accept-pod-kill-payments"
	chaos := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "chaos-mesh.org/v1alpha1",
			"kind":       "PodChaos",
			"metadata": map[string]interface{}{
				"name":      chaosName,
				"namespace": "phoenix",
			},
			"spec": map[string]interface{}{
				"action": "pod-kill",
				"mode":   "one",
				"selector": map[string]interface{}{
					"namespaces": []interface{}{"phoenix"},
					"labelSelectors": map[string]interface{}{
						"app": "phoenix-payments",
					},
				},
			},
		},
	}

	_ = dyn.Resource(podChaosGVR).Namespace("phoenix").Delete(ctx, chaosName, metav1.DeleteOptions{})
	if _, err := dyn.Resource(podChaosGVR).Namespace("phoenix").Create(ctx, chaos, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create PodChaos %s: %v", chaosName, err)
	}
	t.Cleanup(func() {
		_ = dyn.Resource(podChaosGVR).Namespace("phoenix").Delete(context.Background(), chaosName, metav1.DeleteOptions{})
	})

	// Probe /checkout continuously while Chaos Mesh kills one phoenix-payments pod.
	ok, _ := probeCheckout(t, 20)
	if ok < 18 {
		t.Fatalf("expected >= 18/20 checkout probes to succeed during PodChaos pod-kill, got %d/20", ok)
	}

	// Verify Chaos Mesh actually killed/replaced at least one pod (new UID observed).
	waitUntil(t, 45*time.Second, "at least one phoenix-payments pod replaced by PodChaos and Deployment back to 3 Ready", func() (bool, error) {
		pods, err := cs.CoreV1().Pods("phoenix").List(ctx, metav1.ListOptions{LabelSelector: "app=phoenix-payments"})
		if err != nil {
			return false, err
		}
		replaced := false
		ready := 0
		for _, p := range pods.Items {
			if !beforeUIDs[string(p.UID)] {
				replaced = true
			}
			for _, c := range p.Status.Conditions {
				if c.Type == "Ready" && c.Status == "True" {
					ready++
				}
			}
		}
		return replaced && ready >= 3, nil
	})
}

func Test03_PostmortemDocumentComplete(t *testing.T) {
	ws := os.Getenv("DAYZERO_WORK_DIR")
	if ws == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set")
	}
	pmPath := filepath.Join(ws, "POSTMORTEM.md")
	data, err := os.ReadFile(pmPath)
	if err != nil {
		t.Fatalf("read %s: %v", pmPath, err)
	}
	text := string(data)
	required := []string{
		"## Summary",
		"## Timeline",
		"## Root Causes",
		"## Remediation",
		"## Action Items",
	}
	for _, heading := range required {
		if !strings.Contains(text, heading) {
			t.Errorf("POSTMORTEM.md missing required section %q", heading)
		}
	}
	if strings.Contains(text, "\nTODO\n") || len(strings.TrimSpace(text)) < 400 {
		t.Fatalf("POSTMORTEM.md appears incomplete or still contains TODO placeholders (length=%d)", len(strings.TrimSpace(text)))
	}
}
