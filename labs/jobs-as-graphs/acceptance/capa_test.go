package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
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
	workflowGVR = schema.GroupVersionResource{
		Group:    "argoproj.io",
		Version:  "v1alpha1",
		Resource: "workflows",
	}
	workflowTemplateGVR = schema.GroupVersionResource{
		Group:    "argoproj.io",
		Version:  "v1alpha1",
		Resource: "workflowtemplates",
	}
)

func newClients(t *testing.T) (*kubernetes.Clientset, dynamic.Interface) {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	cfg, err := clientcmd.BuildConfigFromFlags("", kc)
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
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("timed out after %s waiting for %s (last error: %v)", timeout, desc, lastErr)
}

func findAggregateSummary(wf *unstructured.Unstructured) string {
	raw, err := json.Marshal(wf.Object["status"])
	if err != nil {
		return ""
	}
	return string(raw)
}

func Test01_WorkflowTemplateDAGFanOutAndAggregation(t *testing.T) {
	_, dyn := newClients(t)
	ctx := context.Background()

	if _, err := dyn.Resource(workflowTemplateGVR).Namespace("phoenix").Get(ctx, "phoenix-settlement-dag", metav1.GetOptions{}); err != nil {
		t.Fatalf("WorkflowTemplate phoenix/phoenix-settlement-dag missing: %v", err)
	}

	wfName := "accept-direct-42"
	_ = dyn.Resource(workflowGVR).Namespace("phoenix").Delete(ctx, wfName, metav1.DeleteOptions{})

	wf := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "argoproj.io/v1alpha1",
			"kind":       "Workflow",
			"metadata": map[string]interface{}{
				"name":      wfName,
				"namespace": "phoenix",
			},
			"spec": map[string]interface{}{
				"serviceAccountName": "phoenix-workflow-sa",
				"workflowTemplateRef": map[string]interface{}{
					"name": "phoenix-settlement-dag",
				},
				"arguments": map[string]interface{}{
					"parameters": []interface{}{
						map[string]interface{}{
							"name":  "batch_id",
							"value": "direct-42",
						},
					},
				},
			},
		},
	}

	if _, err := dyn.Resource(workflowGVR).Namespace("phoenix").Create(ctx, wf, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create Workflow %s: %v", wfName, err)
	}
	t.Cleanup(func() {
		_ = dyn.Resource(workflowGVR).Namespace("phoenix").Delete(context.Background(), wfName, metav1.DeleteOptions{})
	})

	waitUntil(t, 120*time.Second, "Workflow accept-direct-42 Succeeded with 3 shards aggregated", func() (bool, error) {
		cur, err := dyn.Resource(workflowGVR).Namespace("phoenix").Get(ctx, wfName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		phase, _, _ := unstructured.NestedString(cur.Object, "status", "phase")
		if phase == "Failed" || phase == "Error" {
			msg, _, _ := unstructured.NestedString(cur.Object, "status", "message")
			t.Fatalf("workflow ended in phase %s: %s", phase, msg)
		}
		if phase != "Succeeded" {
			return false, fmt.Errorf("phase=%s", phase)
		}
		statusJSON := findAggregateSummary(cur)
		for _, want := range []string{"direct-42:us-east:ok", "direct-42:eu-west:ok", "direct-42:ap-south:ok", "batch=direct-42"} {
			if !strings.Contains(statusJSON, want) {
				return false, fmt.Errorf("workflow status missing %q", want)
			}
		}
		return true, nil
	})
}

func Test02_ArgoEventsWebhookTriggersWorkflow(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	// Send HTTP POST to EventSource phoenix-webhook-eventsource-svc:12000/settlement via K8s Service proxy.
	payload := []byte(`{"batch_id":"event-99"}`)
	waitUntil(t, 45*time.Second, "POST EventSource webhook accepted", func() (bool, error) {
		req := cs.CoreV1().RESTClient().Post().
			Namespace("phoenix").
			Resource("services").
			Name("http:phoenix-webhook-eventsource-svc:12000").
			SubResource("proxy").
			Suffix("settlement").
			SetHeader("Content-Type", "application/json").
			Body(payload)
		raw, err := req.DoRaw(ctx)
		if err != nil {
			return false, fmt.Errorf("%v (%s)", err, string(raw))
		}
		return true, nil
	})

	waitUntil(t, 120*time.Second, "Sensor-triggered Workflow for event-99 Succeeded", func() (bool, error) {
		list, err := dyn.Resource(workflowGVR).Namespace("phoenix").List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, err
		}
		for i := range list.Items {
			wf := &list.Items[i]
			if !strings.HasPrefix(wf.GetName(), "settlement-evt-") {
				continue
			}
			phase, _, _ := unstructured.NestedString(wf.Object, "status", "phase")
			statusJSON := findAggregateSummary(wf)
			if phase == "Succeeded" && strings.Contains(statusJSON, "batch=event-99") && strings.Contains(statusJSON, "event-99:us-east:ok") {
				return true, nil
			}
		}
		return false, fmt.Errorf("no succeeded settlement-evt-* workflow for event-99 yet (%d workflows total)", len(list.Items))
	})
}
