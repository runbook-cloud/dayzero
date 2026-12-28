package acceptance_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type labPorts struct {
	prom string
	am   string
	app  string
	sink string
}

type promTargetsResp struct {
	Status string `json:"status"`
	Data   struct {
		ActiveTargets []struct {
			Labels map[string]string `json:"labels"`
			Health string            `json:"health"`
		} `json:"activeTargets"`
	} `json:"data"`
}

type promQueryResp struct {
	Status string `json:"status"`
	Data   struct {
		Result []struct {
			Metric map[string]string `json:"metric"`
			Value  []any             `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

type promAlertsResp struct {
	Status string `json:"status"`
	Data   struct {
		Alerts []struct {
			Labels map[string]string `json:"labels"`
			State  string            `json:"state"`
		} `json:"alerts"`
	} `json:"data"`
}

type amAlert struct {
	Labels map[string]string `json:"labels"`
	Status struct {
		State       string   `json:"state"`
		InhibitedBy []string `json:"inhibitedBy"`
	} `json:"status"`
}

type sinkEntry struct {
	ReceiverQuery string `json:"receiver_query"`
	Payload       struct {
		Receiver string `json:"receiver"`
		Status   string `json:"status"`
		Alerts   []struct {
			Labels map[string]string `json:"labels"`
		} `json:"alerts"`
	} `json:"payload"`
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
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=slo-and-alerts first")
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

func loadPorts(t *testing.T) labPorts {
	t.Helper()
	stateDir := os.Getenv("DAYZERO_STATE_DIR")
	if stateDir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	f, err := os.Open(filepath.Join(stateDir, "ports.env"))
	if err != nil {
		t.Fatalf("open ports.env: %v", err)
	}
	defer func() { _ = f.Close() }()
	m := make(map[string]string)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if ok {
			m[k] = v
		}
	}
	p := labPorts{prom: m["PROM_PORT"], am: m["AM_PORT"], app: m["APP_PORT"], sink: m["SINK_PORT"]}
	if p.prom == "" || p.am == "" || p.app == "" || p.sink == "" {
		t.Fatalf("incomplete ports.env: %+v", p)
	}
	return p
}

func newClientset(t *testing.T) *kubernetes.Clientset {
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
	return cs
}

func httpClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}

func httpGetJSON(t *testing.T, rawURL string, out any) error {
	t.Helper()
	resp, err := httpClient().Get(rawURL)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("GET %s returned %d: %s", rawURL, resp.StatusCode, string(body))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func setAppErrorRate(t *testing.T, appPort, rate string) {
	t.Helper()
	resp, err := httpClient().Post(fmt.Sprintf("http://127.0.0.1:%s/admin/error-rate?rate=%s", appPort, rate), "text/plain", nil)
	if err != nil {
		t.Fatalf("set error rate %s: %v", rate, err)
	}
	_ = resp.Body.Close()
}

func sendTraffic(appPort string, count int, query string) {
	cl := httpClient()
	for i := 0; i < count; i++ {
		resp, err := cl.Get(fmt.Sprintf("http://127.0.0.1:%s/checkout%s", appPort, query))
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}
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

func Test01_PrometheusTargetsAndRecordingRules(t *testing.T) {
	_ = requireKubeconfig(t)
	ports := loadPorts(t)

	setAppErrorRate(t, ports.app, "0")
	sendTraffic(ports.app, 10, "")

	waitUntil(t, 30*time.Second, "phoenix-checkout Prometheus target up", func() (bool, error) {
		var tr promTargetsResp
		if err := httpGetJSON(t, fmt.Sprintf("http://127.0.0.1:%s/api/v1/targets", ports.prom), &tr); err != nil {
			return false, err
		}
		for _, tgt := range tr.Data.ActiveTargets {
			if tgt.Labels["job"] == "phoenix-checkout" && tgt.Health == "up" {
				return true, nil
			}
		}
		return false, nil
	})

	// Generate a second burst so rate() has >= 2 scrapes.
	sendTraffic(ports.app, 10, "")

	for _, rule := range []string{
		"phoenix:http_requests:rate5m",
		"phoenix:http_errors:ratio_rate5m",
		"phoenix:http_request_duration_seconds:p95_5m",
	} {
		waitUntil(t, 30*time.Second, "recording rule "+rule, func() (bool, error) {
			sendTraffic(ports.app, 2, "")
			var qr promQueryResp
			qURL := fmt.Sprintf("http://127.0.0.1:%s/api/v1/query?query=%s", ports.prom, url.QueryEscape(rule))
			if err := httpGetJSON(t, qURL, &qr); err != nil {
				return false, err
			}
			return qr.Status == "success" && len(qr.Data.Result) > 0, nil
		})
	}
}

func Test02_TraceContextAndStructuredLogCorrelation(t *testing.T) {
	cs := newClientset(t)
	ports := loadPorts(t)

	traceID := "4bf92f3577b34da6a3ce929d0e0e4736"
	parentSpan := "00f067aa0ba902b7"
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%s/checkout", ports.app), nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("traceparent", fmt.Sprintf("00-%s-%s-01", traceID, parentSpan))

	resp, err := httpClient().Do(req)
	if err != nil {
		t.Fatalf("GET /checkout: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	gotTP := resp.Header.Get("traceparent")
	parts := strings.Split(gotTP, "-")
	if len(parts) != 4 || parts[1] != traceID || parts[2] == parentSpan || len(parts[2]) != 16 {
		t.Fatalf("expected propagated W3C traceparent preserving trace_id %s with new span_id, got %q", traceID, gotTP)
	}

	pods, err := cs.CoreV1().Pods("observability").List(context.Background(), metav1.ListOptions{LabelSelector: "app=phoenix-checkout"})
	if err != nil || len(pods.Items) == 0 {
		t.Fatalf("list phoenix-checkout pods: err=%v count=%d", err, len(pods.Items))
	}

	logBytes, err := cs.CoreV1().Pods("observability").GetLogs(pods.Items[0].Name, &corev1.PodLogOptions{}).DoRaw(context.Background())
	if err != nil {
		t.Fatalf("read phoenix-checkout logs: %v", err)
	}

	foundLog := false
	for _, line := range strings.Split(string(logBytes), "\n") {
		if !strings.Contains(line, traceID) {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec["trace_id"] == traceID && rec["parent_span_id"] == parentSpan && rec["http.route"] == "/checkout" {
			foundLog = true
			break
		}
	}
	if !foundLog {
		t.Fatalf("expected structured JSON log correlating trace_id=%s and parent_span_id=%s", traceID, parentSpan)
	}
}

func Test03_BurnRateAlertFiresUnderInjectedErrors(t *testing.T) {
	_ = requireKubeconfig(t)
	ports := loadPorts(t)

	// Clear alert sink and inject 50% 5xx errors.
	delReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("http://127.0.0.1:%s/alerts", ports.sink), nil)
	if resp, err := httpClient().Do(delReq); err == nil {
		_ = resp.Body.Close()
	}

	setAppErrorRate(t, ports.app, "0.5")
	t.Cleanup(func() {
		setAppErrorRate(t, ports.app, "0")
	})

	waitUntil(t, 45*time.Second, "PhoenixCheckoutFastBurn firing in Prometheus", func() (bool, error) {
		sendTraffic(ports.app, 10, "")
		var ar promAlertsResp
		if err := httpGetJSON(t, fmt.Sprintf("http://127.0.0.1:%s/api/v1/alerts", ports.prom), &ar); err != nil {
			return false, err
		}
		for _, a := range ar.Data.Alerts {
			if a.Labels["alertname"] == "PhoenixCheckoutFastBurn" && a.State == "firing" {
				return true, nil
			}
		}
		return false, nil
	})
}

func Test04_AlertmanagerRoutingAndInhibition(t *testing.T) {
	_ = requireKubeconfig(t)
	ports := loadPorts(t)

	setAppErrorRate(t, ports.app, "0.5")
	t.Cleanup(func() {
		setAppErrorRate(t, ports.app, "0")
	})

	// Verify Alertmanager shows FastBurn active and SlowBurn inhibited (suppressed).
	waitUntil(t, 45*time.Second, "Alertmanager FastBurn active and SlowBurn suppressed", func() (bool, error) {
		sendTraffic(ports.app, 8, "")
		var alerts []amAlert
		if err := httpGetJSON(t, fmt.Sprintf("http://127.0.0.1:%s/api/v2/alerts?inhibited=true", ports.am), &alerts); err != nil {
			return false, err
		}
		fastActive := false
		slowSuppressed := false
		for _, a := range alerts {
			if a.Labels["alertname"] == "PhoenixCheckoutFastBurn" && a.Status.State == "active" {
				fastActive = true
			}
			if a.Labels["alertname"] == "PhoenixCheckoutSlowBurn" && a.Status.State == "suppressed" && len(a.Status.InhibitedBy) > 0 {
				slowSuppressed = true
			}
		}
		return fastActive && slowSuppressed, nil
	})

	// Verify wren-alert-sink received the routed wren-pager webhook for PhoenixCheckoutFastBurn.
	waitUntil(t, 30*time.Second, "wren-alert-sink received wren-pager webhook", func() (bool, error) {
		var entries []sinkEntry
		if err := httpGetJSON(t, fmt.Sprintf("http://127.0.0.1:%s/alerts", ports.sink), &entries); err != nil {
			return false, err
		}
		for _, e := range entries {
			if e.ReceiverQuery != "pager" && e.Payload.Receiver != "wren-pager" {
				continue
			}
			for _, a := range e.Payload.Alerts {
				if a.Labels["alertname"] == "PhoenixCheckoutFastBurn" {
					return true, nil
				}
			}
		}
		return false, nil
	})
}

func Test05_AlertResolvesWhenErrorsStop(t *testing.T) {
	_ = requireKubeconfig(t)
	ports := loadPorts(t)

	setAppErrorRate(t, ports.app, "0")

	waitUntil(t, 60*time.Second, "PhoenixCheckoutFastBurn resolved", func() (bool, error) {
		// Send healthy requests so 1m error ratio drops below 1.44% threshold quickly.
		sendTraffic(ports.app, 80, "")
		var ar promAlertsResp
		if err := httpGetJSON(t, fmt.Sprintf("http://127.0.0.1:%s/api/v1/alerts", ports.prom), &ar); err != nil {
			return false, err
		}
		for _, a := range ar.Data.Alerts {
			if a.Labels["alertname"] == "PhoenixCheckoutFastBurn" && a.State == "firing" {
				return false, nil
			}
		}
		return true, nil
	})
}

func Test06_SLODashboardJSONValid(t *testing.T) {
	workDir := os.Getenv("DAYZERO_WORK_DIR")
	if workDir == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set")
	}
	raw, err := os.ReadFile(filepath.Join(workDir, "config", "slo-dashboard.json"))
	if err != nil {
		t.Fatalf("read slo-dashboard.json: %v", err)
	}
	var dash grafanaDashboard
	if err := json.Unmarshal(raw, &dash); err != nil {
		t.Fatalf("parse slo-dashboard.json: %v", err)
	}
	if dash.Title == "" || len(dash.Panels) < 4 {
		t.Fatalf("expected non-empty title and >= 4 panels, got title=%q panels=%d", dash.Title, len(dash.Panels))
	}
	var exprs strings.Builder
	for _, p := range dash.Panels {
		for _, tgt := range p.Targets {
			exprs.WriteString(tgt.Expr)
			exprs.WriteString("\n")
		}
	}
	combined := exprs.String()
	for _, want := range []string{
		"phoenix:http_requests:rate5m",
		"phoenix:http_errors:ratio_rate5m",
		"phoenix:http_request_duration_seconds:p95_5m",
		"0.001",
	} {
		if !strings.Contains(combined, want) {
			t.Errorf("expected dashboard PromQL queries to include %q", want)
		}
	}
}
