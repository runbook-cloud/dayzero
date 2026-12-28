package acceptance_test

import (
	"context"
	"fmt"
	"os"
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

var (
	rolloutGVR = schema.GroupVersionResource{
		Group:    "argoproj.io",
		Version:  "v1alpha1",
		Resource: "rollouts",
	}
	analysisTemplateGVR = schema.GroupVersionResource{
		Group:    "argoproj.io",
		Version:  "v1alpha1",
		Resource: "analysistemplates",
	}
	analysisRunGVR = schema.GroupVersionResource{
		Group:    "argoproj.io",
		Version:  "v1alpha1",
		Resource: "analysisruns",
	}
)

func requireKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=safe-canary first")
	}
	absKC, err := filepath.Abs(kc)
	if err != nil {
		t.Fatalf("resolve DAYZERO_KUBECONFIG %q: %v", kc, err)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		forbidden := filepath.Clean(filepath.Join(home, ".kube")) + string(filepath.Separator)
		if strings.HasPrefix(absKC, forbidden) || absKC == filepath.Clean(filepath.Join(home, ".kube")) {
			t.Fatalf("DAYZERO_KUBECONFIG %q must not point inside %s", absKC, forbidden)
		}
	}
	if _, err := os.Stat(absKC); err != nil {
		t.Fatalf("DAYZERO_KUBECONFIG %q does not exist: %v", absKC, err)
	}
	return absKC
}

func newClients(t *testing.T) (*kubernetes.Clientset, dynamic.Interface) {
	t.Helper()
	kc := requireKubeconfig(t)
	restCfg, err := clientcmd.BuildConfigFromFlags("", kc)
	if err != nil {
		t.Fatalf("load kubeconfig: %v", err)
	}
	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create clientset: %v", err)
	}
	dyn, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create dynamic client: %v", err)
	}
	return cs, dyn
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, fn func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := fn()
		if err != nil {
			lastErr = err
		} else if ok {
			return
		}
		time.Sleep(2 * time.Second)
	}
	if lastErr != nil {
		t.Fatalf("timed out after %v waiting for %s (last error: %v)", timeout, desc, lastErr)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func updateRolloutEnv(t *testing.T, dyn dynamic.Interface, name, version, errorRate string) {
	t.Helper()
	ctx := context.Background()
	waitUntil(t, 15*time.Second, "update rollout "+name, func() (bool, error) {
		obj, err := dyn.Resource(rolloutGVR).Namespace("rollouts").Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		containers, found, err := unstructured.NestedSlice(obj.Object, "spec", "template", "spec", "containers")
		if err != nil || !found || len(containers) == 0 {
			return false, fmt.Errorf("rollout %s has no containers", name)
		}
		c0, _ := containers[0].(map[string]any)
		envList, _, _ := unstructured.NestedSlice(c0, "env")
		updated := make([]any, 0, len(envList))
		for _, item := range envList {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch m["name"] {
			case "APP_VERSION":
				m["value"] = version
			case "ERROR_RATE":
				m["value"] = errorRate
			}
			updated = append(updated, m)
		}
		c0["env"] = updated
		containers[0] = c0
		if err := unstructured.SetNestedSlice(obj.Object, containers, "spec", "template", "spec", "containers"); err != nil {
			return false, err
		}
		_, err = dyn.Resource(rolloutGVR).Namespace("rollouts").Update(ctx, obj, metav1.UpdateOptions{})
		return err == nil, err
	})
}

func waitRolloutPhase(t *testing.T, dyn dynamic.Interface, name, wantPhase string, timeout time.Duration) *unstructured.Unstructured {
	t.Helper()
	var got *unstructured.Unstructured
	waitUntil(t, timeout, fmt.Sprintf("rollout %s phase=%s", name, wantPhase), func() (bool, error) {
		obj, err := dyn.Resource(rolloutGVR).Namespace("rollouts").Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
		if phase == wantPhase {
			got = obj
			return true, nil
		}
		return false, nil
	})
	return got
}

func hasAnalysisRunPhase(t *testing.T, dyn dynamic.Interface, rolloutPrefix, wantPhase string) bool {
	t.Helper()
	list, err := dyn.Resource(analysisRunGVR).Namespace("rollouts").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		return false
	}
	for _, item := range list.Items {
		if !strings.HasPrefix(item.GetName(), rolloutPrefix) {
			continue
		}
		phase, _, _ := unstructured.NestedString(item.Object, "status", "phase")
		if phase == wantPhase {
			return true
		}
	}
	return false
}

func Test01_ArgoRolloutsAndBaselineHealthy(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	dep, err := cs.AppsV1().Deployments("argo-rollouts").Get(ctx, "argo-rollouts", metav1.GetOptions{})
	if err != nil || dep.Status.AvailableReplicas < 1 {
		t.Fatalf("argo-rollouts controller not available: err=%v dep=%+v", err, dep)
	}

	if _, err := dyn.Resource(analysisTemplateGVR).Namespace("rollouts").Get(ctx, "phoenix-success-rate", metav1.GetOptions{}); err != nil {
		t.Fatalf("AnalysisTemplate phoenix-success-rate missing: %v", err)
	}

	waitRolloutPhase(t, dyn, "phoenix-canary", "Healthy", 60*time.Second)
	waitRolloutPhase(t, dyn, "phoenix-bluegreen", "Healthy", 60*time.Second)
}

func Test02_CanaryHealthyPromotionWithAnalysis(t *testing.T) {
	_, dyn := newClients(t)

	updateRolloutEnv(t, dyn, "phoenix-canary", "v2-good", "0.0")

	waitUntil(t, 90*time.Second, "phoenix-canary AnalysisRun Successful and Rollout Healthy", func() (bool, error) {
		obj, err := dyn.Resource(rolloutGVR).Namespace("rollouts").Get(context.Background(), "phoenix-canary", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
		stableHash, _, _ := unstructured.NestedString(obj.Object, "status", "stableRS")
		curHash, _, _ := unstructured.NestedString(obj.Object, "status", "currentPodHash")
		return phase == "Healthy" && stableHash != "" && stableHash == curHash && hasAnalysisRunPhase(t, dyn, "phoenix-canary", "Successful"), nil
	})
}

func Test03_CanaryAutoAbortAndRollbackOnErrors(t *testing.T) {
	_, dyn := newClients(t)
	ctx := context.Background()

	beforeObj, err := dyn.Resource(rolloutGVR).Namespace("rollouts").Get(ctx, "phoenix-canary", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get phoenix-canary before bad release: %v", err)
	}
	stableBefore, _, _ := unstructured.NestedString(beforeObj.Object, "status", "stableRS")

	updateRolloutEnv(t, dyn, "phoenix-canary", "v3-bad", "0.8")

	waitUntil(t, 90*time.Second, "phoenix-canary aborted (Degraded) with Failed AnalysisRun", func() (bool, error) {
		obj, err := dyn.Resource(rolloutGVR).Namespace("rollouts").Get(ctx, "phoenix-canary", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
		aborted, _, _ := unstructured.NestedBool(obj.Object, "status", "abort")
		stableNow, _, _ := unstructured.NestedString(obj.Object, "status", "stableRS")
		return phase == "Degraded" && aborted && stableNow == stableBefore && hasAnalysisRunPhase(t, dyn, "phoenix-canary", "Failed"), nil
	})

	// Restore healthy v2-good and confirm Rollout recovers to Healthy.
	updateRolloutEnv(t, dyn, "phoenix-canary", "v2-good", "0.0")
	waitRolloutPhase(t, dyn, "phoenix-canary", "Healthy", 60*time.Second)
}

func Test04_BlueGreenPrePromotionAnalysisAndSwitch(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	svcBefore, err := cs.CoreV1().Services("rollouts").Get(ctx, "phoenix-bluegreen-active", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get phoenix-bluegreen-active: %v", err)
	}
	hashBefore := svcBefore.Spec.Selector["rollouts-pod-template-hash"]

	updateRolloutEnv(t, dyn, "phoenix-bluegreen", "v2-bg", "0.0")

	waitUntil(t, 90*time.Second, "phoenix-bluegreen Healthy with activeService switched", func() (bool, error) {
		obj, err := dyn.Resource(rolloutGVR).Namespace("rollouts").Get(ctx, "phoenix-bluegreen", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
		svcNow, err := cs.CoreV1().Services("rollouts").Get(ctx, "phoenix-bluegreen-active", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		hashNow := svcNow.Spec.Selector["rollouts-pod-template-hash"]
		return phase == "Healthy" && hashNow != "" && hashNow != hashBefore && hasAnalysisRunPhase(t, dyn, "phoenix-bluegreen", "Successful"), nil
	})
}

func Test05_BlueGreenAbortsBadPreview(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	svcBefore, err := cs.CoreV1().Services("rollouts").Get(ctx, "phoenix-bluegreen-active", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get phoenix-bluegreen-active: %v", err)
	}
	hashBefore := svcBefore.Spec.Selector["rollouts-pod-template-hash"]

	updateRolloutEnv(t, dyn, "phoenix-bluegreen", "v3-bg-bad", "0.8")

	waitUntil(t, 90*time.Second, "phoenix-bluegreen aborted without switching activeService", func() (bool, error) {
		obj, err := dyn.Resource(rolloutGVR).Namespace("rollouts").Get(ctx, "phoenix-bluegreen", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
		aborted, _, _ := unstructured.NestedBool(obj.Object, "status", "abort")
		return phase == "Degraded" && aborted && hasAnalysisRunPhase(t, dyn, "phoenix-bluegreen", "Failed"), nil
	})

	svcAfter, err := cs.CoreV1().Services("rollouts").Get(ctx, "phoenix-bluegreen-active", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get phoenix-bluegreen-active after abort: %v", err)
	}
	if svcAfter.Spec.Selector["rollouts-pod-template-hash"] != hashBefore {
		t.Fatalf("expected phoenix-bluegreen-active to remain on %q after bad preview abort, got %q",
			hashBefore, svcAfter.Spec.Selector["rollouts-pod-template-hash"])
	}

	// Restore healthy v2-bg cleanly.
	updateRolloutEnv(t, dyn, "phoenix-bluegreen", "v2-bg", "0.0")
	waitRolloutPhase(t, dyn, "phoenix-bluegreen", "Healthy", 60*time.Second)
}
