package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	flowcontrolv1 "k8s.io/api/flowcontrol/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type scaleReport struct {
	KWOKNodesReady            int    `json:"kwok_nodes_ready"`
	ScalePodsReady            int    `json:"scale_pods_ready"`
	QuorumListMS              int64  `json:"quorum_list_ms"`
	CachedListMS              int64  `json:"cached_list_ms"`
	APIServerInflightRequests int    `json:"apiserver_inflight_requests"`
	APIServerRequestsTotal    int    `json:"apiserver_requests_total"`
	APFPriorityLevel          string `json:"apf_priority_level"`
}

type grafanaDashboard struct {
	Title  string `json:"title"`
	Panels []struct {
		Title   string `json:"title"`
		Targets []struct {
			Expr string `json:"expr"`
		} `json:"targets"`
	} `json:"panels"`
}

func requireKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=thousand-nodes first")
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

func requireWorkDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("DAYZERO_WORK_DIR")
	if dir == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set; run tests via make check LAB=thousand-nodes")
	}
	return dir
}

func requireStateDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("DAYZERO_STATE_DIR")
	if dir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set; run tests via make check LAB=thousand-nodes")
	}
	return dir
}

func newClientset(t *testing.T) *kubernetes.Clientset {
	t.Helper()
	kc := requireKubeconfig(t)
	restCfg, err := clientcmd.BuildConfigFromFlags("", kc)
	if err != nil {
		t.Fatalf("load kubeconfig %q: %v", kc, err)
	}
	restCfg.QPS = 100
	restCfg.Burst = 200
	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create kubernetes clientset: %v", err)
	}
	return cs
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
		time.Sleep(1 * time.Second)
	}
	if lastErr != nil {
		t.Fatalf("timed out after %v waiting for %s (last error: %v)", timeout, desc, lastErr)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func Test01_ThousandKWOKNodesReady(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	nodes, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: "type=kwok"})
	if err != nil {
		t.Fatalf("list KWOK nodes: %v", err)
	}
	readyKWOK := 0
	for _, n := range nodes.Items {
		for _, c := range n.Status.Conditions {
			if c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue {
				readyKWOK++
				break
			}
		}
	}
	if readyKWOK < 1000 {
		t.Fatalf("expected at least 1000 Ready KWOK nodes (label type=kwok), got %d (total=%d)", readyKWOK, len(nodes.Items))
	}

	// Ensure real kind control-plane node is also Ready.
	cpNodes, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: "node-role.kubernetes.io/control-plane"})
	if err != nil || len(cpNodes.Items) == 0 {
		t.Fatalf("expected real kind control-plane node, err=%v count=%d", err, len(cpNodes.Items))
	}
}

func Test02_SimulatedWorkloadScheduledAcrossKWOKNodes(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	dep, err := cs.AppsV1().Deployments("ledger-scale").Get(ctx, "phoenix-scale", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get deployment ledger-scale/phoenix-scale: %v", err)
	}
	if dep.Status.ReadyReplicas < 200 {
		t.Fatalf("expected at least 200 ReadyReplicas for ledger-scale/phoenix-scale, got %d", dep.Status.ReadyReplicas)
	}

	pods, err := cs.CoreV1().Pods("ledger-scale").List(ctx, metav1.ListOptions{LabelSelector: "app=phoenix-scale"})
	if err != nil {
		t.Fatalf("list phoenix-scale pods: %v", err)
	}
	distinctNodes := make(map[string]bool)
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodRunning && p.Spec.NodeName != "" {
			distinctNodes[p.Spec.NodeName] = true
		}
	}
	if len(distinctNodes) < 50 {
		t.Fatalf("expected phoenix-scale pods spread across >= 50 distinct KWOK nodes, got %d", len(distinctNodes))
	}
}

func Test03_APIPriorityAndFairnessConfigured(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	plc, err := cs.FlowcontrolV1().PriorityLevelConfigurations().Get(ctx, "wren-scale-guard", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get PriorityLevelConfiguration wren-scale-guard: %v", err)
	}
	if plc.Spec.Type != flowcontrolv1.PriorityLevelEnablementLimited || plc.Spec.Limited == nil {
		t.Fatalf("expected Limited PriorityLevelConfiguration, got %+v", plc.Spec)
	}

	fs, err := cs.FlowcontrolV1().FlowSchemas().Get(ctx, "wren-scale-guard", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get FlowSchema wren-scale-guard: %v", err)
	}
	if fs.Spec.PriorityLevelConfiguration.Name != "wren-scale-guard" {
		t.Fatalf("expected FlowSchema to reference wren-scale-guard, got %q", fs.Spec.PriorityLevelConfiguration.Name)
	}
	for _, c := range fs.Status.Conditions {
		if c.Type == flowcontrolv1.FlowSchemaConditionDangling && c.Status == flowcontrolv1.ConditionTrue {
			t.Fatalf("FlowSchema wren-scale-guard is Dangling=True: %s", c.Message)
		}
	}
}

func Test04_WatchCacheVsQuorumListAndMetrics(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	// Verify watch-cache LIST (resourceVersion=0) returns >= 1000 nodes.
	cachedNodes, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{
		LabelSelector:   "type=kwok",
		ResourceVersion: "0",
	})
	if err != nil {
		t.Fatalf("cached LIST nodes (resourceVersion=0): %v", err)
	}
	if len(cachedNodes.Items) < 1000 {
		t.Fatalf("expected >= 1000 KWOK nodes from watch cache, got %d", len(cachedNodes.Items))
	}

	// Verify kube-apiserver /metrics exposes key control-plane SLO metrics.
	rawMetrics, err := cs.RESTClient().Get().AbsPath("/metrics").DoRaw(ctx)
	if err != nil {
		t.Fatalf("GET /metrics from kube-apiserver: %v", err)
	}
	metricsStr := string(rawMetrics)
	for _, want := range []string{
		"apiserver_request_duration_seconds_bucket",
		"apiserver_current_inflight_requests",
		"apiserver_request_total",
	} {
		if !strings.Contains(metricsStr, want) {
			t.Errorf("expected kube-apiserver /metrics to expose %q", want)
		}
	}

	// Verify scale-report.json produced in DAYZERO_STATE_DIR.
	reportPath := filepath.Join(requireStateDir(t), "scale-report.json")
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read %q: %v", reportPath, err)
	}
	var rep scaleReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("parse scale-report.json: %v\n%s", err, string(raw))
	}
	if rep.KWOKNodesReady < 1000 {
		t.Errorf("expected kwok_nodes_ready >= 1000, got %d", rep.KWOKNodesReady)
	}
	if rep.ScalePodsReady < 200 {
		t.Errorf("expected scale_pods_ready >= 200, got %d", rep.ScalePodsReady)
	}
	if rep.APFPriorityLevel != "wren-scale-guard" {
		t.Errorf("expected apf_priority_level \"wren-scale-guard\", got %q", rep.APFPriorityLevel)
	}
	if rep.QuorumListMS <= 0 || rep.CachedListMS <= 0 {
		t.Errorf("expected positive quorum_list_ms and cached_list_ms, got quorum=%d cached=%d", rep.QuorumListMS, rep.CachedListMS)
	}
}

func Test05_ControlPlaneDashboardJSONValid(t *testing.T) {
	dashPath := filepath.Join(requireWorkDir(t), "config", "control-plane-dashboard.json")
	raw, err := os.ReadFile(dashPath)
	if err != nil {
		t.Fatalf("read %q: %v", dashPath, err)
	}
	var dash grafanaDashboard
	if err := json.Unmarshal(raw, &dash); err != nil {
		t.Fatalf("parse dashboard JSON: %v", err)
	}
	if dash.Title == "" {
		t.Errorf("dashboard title must not be empty")
	}
	if len(dash.Panels) < 4 {
		t.Fatalf("expected at least 4 dashboard panels, got %d", len(dash.Panels))
	}

	allExprs := strings.Builder{}
	for _, p := range dash.Panels {
		for _, tgt := range p.Targets {
			allExprs.WriteString(tgt.Expr)
			allExprs.WriteString("\n")
		}
	}
	combined := allExprs.String()
	for _, want := range []string{
		"apiserver_request_duration_seconds_bucket",
		"apiserver_current_inflight_requests",
		"apiserver_flowcontrol_rejected_requests_total",
		"etcd_disk_wal_fsync_duration_seconds_bucket",
	} {
		if !strings.Contains(combined, want) {
			t.Errorf("expected dashboard PromQL queries to cover %q", want)
		}
	}
}

func Test06_ScaleChurnAndRecovery(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	scaleTo := func(replicas int32) {
		t.Helper()
		s, err := cs.AppsV1().Deployments("ledger-scale").GetScale(ctx, "phoenix-scale", metav1.GetOptions{})
		if err != nil {
			t.Fatalf("get scale for phoenix-scale: %v", err)
		}
		s.Spec.Replicas = replicas
		if _, err := cs.AppsV1().Deployments("ledger-scale").UpdateScale(ctx, "phoenix-scale", s, metav1.UpdateOptions{}); err != nil {
			t.Fatalf("scale phoenix-scale to %d: %v", replicas, err)
		}
		waitUntil(t, 90*time.Second, fmt.Sprintf("phoenix-scale %d/%d ReadyReplicas", replicas, replicas), func() (bool, error) {
			d, err := cs.AppsV1().Deployments("ledger-scale").Get(ctx, "phoenix-scale", metav1.GetOptions{})
			if err != nil {
				return false, err
			}
			return d.Status.ReadyReplicas == replicas && d.Status.Replicas == replicas, nil
		})
	}

	t.Cleanup(func() {
		s, err := cs.AppsV1().Deployments("ledger-scale").GetScale(context.Background(), "phoenix-scale", metav1.GetOptions{})
		if err == nil && s.Spec.Replicas != 200 {
			s.Spec.Replicas = 200
			_, _ = cs.AppsV1().Deployments("ledger-scale").UpdateScale(context.Background(), "phoenix-scale", s, metav1.UpdateOptions{})
		}
	})

	scaleTo(250)
	scaleTo(200)
}
