package acceptance

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func newClientset(t *testing.T) *kubernetes.Clientset {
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
	return cs
}

func workDir(t *testing.T) string {
	t.Helper()
	wd := os.Getenv("DAYZERO_WORK_DIR")
	if wd == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set")
	}
	return wd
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

func loadQueries(t *testing.T) map[string]string {
	t.Helper()
	path := filepath.Join(workDir(t), "config", "queries.yaml")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()

	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		out[strings.TrimSpace(k)] = v
	}
	return out
}

type promQueryResp struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  []interface{}     `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

func promQuery(ctx context.Context, cs *kubernetes.Clientset, expr string) (promQueryResp, error) {
	raw, err := cs.CoreV1().Services("observability").
		ProxyGet("http", "prometheus", "9090", "/api/v1/query", map[string]string{"query": expr}).
		DoRaw(ctx)
	if err != nil {
		return promQueryResp{}, err
	}
	var resp promQueryResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return promQueryResp{}, fmt.Errorf("parse prom query response: %w (%s)", err, string(raw))
	}
	if resp.Status != "success" {
		return promQueryResp{}, fmt.Errorf("prom query %q status=%s raw=%s", expr, resp.Status, string(raw))
	}
	return resp, nil
}

func sampleFloat(val []interface{}) (float64, error) {
	if len(val) < 2 {
		return 0, fmt.Errorf("unexpected sample tuple %v", val)
	}
	s, ok := val[1].(string)
	if !ok {
		return 0, fmt.Errorf("non-string sample value %v", val[1])
	}
	return strconv.ParseFloat(s, 64)
}

func Test01_KubernetesSDAndRelabelingActive(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	type targetsResp struct {
		Status string `json:"status"`
		Data   struct {
			ActiveTargets []struct {
				Labels map[string]string `json:"labels"`
				Health string            `json:"health"`
			} `json:"activeTargets"`
		} `json:"data"`
	}

	waitUntil(t, 45*time.Second, "phoenix-payments and wren-queue-exporter UP via kubernetes_sd_configs", func() (bool, error) {
		raw, err := cs.CoreV1().Services("observability").
			ProxyGet("http", "prometheus", "9090", "/api/v1/targets", nil).
			DoRaw(ctx)
		if err != nil {
			return false, err
		}
		var tr targetsResp
		if err := json.Unmarshal(raw, &tr); err != nil {
			return false, err
		}
		seenPayments, seenExporter := false, false
		for _, tgt := range tr.Data.ActiveTargets {
			if tgt.Health != "up" || tgt.Labels["namespace"] != "phoenix" {
				continue
			}
			switch tgt.Labels["app"] {
			case "phoenix-payments":
				seenPayments = true
			case "wren-queue-exporter":
				seenExporter = true
			}
		}
		if !seenPayments || !seenExporter {
			return false, fmt.Errorf("targets up: phoenix-payments=%v wren-queue-exporter=%v", seenPayments, seenExporter)
		}
		return true, nil
	})
}

func Test02_PromQLQueriesAndVectorMatching(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()
	queries := loadQueries(t)

	for _, name := range []string{"rate_by_code", "p95_latency", "enriched_with_owner", "avg_queue_depth", "sample_freshness"} {
		if queries[name] == "" {
			t.Fatalf("query %q is empty in config/queries.yaml", name)
		}
	}

	// Wait for at least two scrapes so rate() and histogram_quantile() produce finite non-empty results.
	waitUntil(t, 45*time.Second, "all 5 PCA PromQL queries return expected results", func() (bool, error) {
		rRate, err := promQuery(ctx, cs, queries["rate_by_code"])
		if err != nil || len(rRate.Data.Result) < 1 {
			return false, fmt.Errorf("rate_by_code: err=%v len=%d", err, len(rRate.Data.Result))
		}

		rP95, err := promQuery(ctx, cs, queries["p95_latency"])
		if err != nil || len(rP95.Data.Result) < 1 {
			return false, fmt.Errorf("p95_latency: err=%v len=%d", err, len(rP95.Data.Result))
		}
		vP95, err := sampleFloat(rP95.Data.Result[0].Value)
		if err != nil || math.IsNaN(vP95) || vP95 <= 0 {
			return false, fmt.Errorf("p95_latency invalid value: %v (err=%v)", vP95, err)
		}

		rJoin, err := promQuery(ctx, cs, queries["enriched_with_owner"])
		if err != nil || len(rJoin.Data.Result) < 1 {
			return false, fmt.Errorf("enriched_with_owner: err=%v len=%d", err, len(rJoin.Data.Result))
		}
		m := rJoin.Data.Result[0].Metric
		if m["owner"] != "team-payments" || m["tier"] != "tier-0" {
			return false, fmt.Errorf("enriched_with_owner missing owner/tier labels: %v", m)
		}

		rAvg, err := promQuery(ctx, cs, queries["avg_queue_depth"])
		if err != nil || len(rAvg.Data.Result) < 1 {
			return false, fmt.Errorf("avg_queue_depth: err=%v len=%d", err, len(rAvg.Data.Result))
		}
		vAvg, err := sampleFloat(rAvg.Data.Result[0].Value)
		if err != nil || vAvg < 1 || vAvg > 100 {
			return false, fmt.Errorf("avg_queue_depth out of range: %v", vAvg)
		}

		rFresh, err := promQuery(ctx, cs, queries["sample_freshness"])
		if err != nil || len(rFresh.Data.Result) < 1 {
			return false, fmt.Errorf("sample_freshness: err=%v len=%d", err, len(rFresh.Data.Result))
		}
		vFresh, err := sampleFloat(rFresh.Data.Result[0].Value)
		if err != nil || vFresh < 0 || vFresh > 60 {
			return false, fmt.Errorf("sample_freshness out of range [0,60]: %v", vFresh)
		}

		return true, nil
	})
}

func Test03_RecordingRulesAndAlertmanagerDelivery(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	// Verify recording rules are evaluated and stored.
	waitUntil(t, 45*time.Second, "recording rules phoenix:http_requests:rate1m and p95 populated", func() (bool, error) {
		r1, err := promQuery(ctx, cs, "phoenix:http_requests:rate1m")
		if err != nil || len(r1.Data.Result) < 1 {
			return false, fmt.Errorf("phoenix:http_requests:rate1m empty: err=%v", err)
		}
		r2, err := promQuery(ctx, cs, "phoenix:http_request_duration_seconds:p95")
		if err != nil || len(r2.Data.Result) < 1 {
			return false, fmt.Errorf("phoenix:http_request_duration_seconds:p95 empty: err=%v", err)
		}
		return true, nil
	})

	// Verify Alertmanager delivers WrenQueueLagHigh to wren-alert-sink.
	type sinkResp struct {
		Alerts []struct {
			Labels map[string]string `json:"labels"`
			Status string            `json:"status"`
		} `json:"alerts"`
	}

	waitUntil(t, 60*time.Second, "WrenQueueLagHigh alert delivered to wren-alert-sink", func() (bool, error) {
		raw, err := cs.CoreV1().Services("observability").
			ProxyGet("http", "wren-alert-sink", "9099", "/alerts", nil).
			DoRaw(ctx)
		if err != nil {
			return false, err
		}
		var sr sinkResp
		if err := json.Unmarshal(raw, &sr); err != nil {
			return false, err
		}
		for _, a := range sr.Alerts {
			if a.Labels["alertname"] == "WrenQueueLagHigh" && a.Labels["severity"] == "critical" {
				return true, nil
			}
		}
		return false, fmt.Errorf("WrenQueueLagHigh not yet delivered (%d alerts received)", len(sr.Alerts))
	})
}
