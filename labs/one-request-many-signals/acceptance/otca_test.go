package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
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

func Test01_CollectorHealthCheckAndConfigReady(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	waitUntil(t, 30*time.Second, "otel-collector health_check extension :13133 ready", func() (bool, error) {
		raw, err := cs.CoreV1().Services("observability").
			ProxyGet("http", "otel-collector", "13133", "/", nil).
			DoRaw(ctx)
		if err != nil {
			return false, err
		}
		if !strings.Contains(string(raw), "Server available") {
			return false, fmt.Errorf("unexpected health_check body: %q", string(raw))
		}
		return true, nil
	})
}

func Test02_CorrelatedTracesMetricsLogsAndContextPropagation(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	triggerCheckout := func() (string, string, error) {
		rawResp, err := cs.CoreV1().Services("phoenix").
			ProxyGet("http", "phoenix-api", "8080", "/checkout", nil).
			DoRaw(ctx)
		if err != nil {
			return "", "", fmt.Errorf("GET phoenix-api /checkout: %w", err)
		}
		var checkout struct {
			Status  string `json:"status"`
			TraceID string `json:"trace_id"`
			SpanID  string `json:"span_id"`
		}
		if err := json.Unmarshal(rawResp, &checkout); err != nil || checkout.TraceID == "" {
			return "", "", fmt.Errorf("parse checkout response: err=%v raw=%s", err, string(rawResp))
		}
		return strings.ToLower(checkout.TraceID), strings.ToLower(checkout.SpanID), nil
	}

	traceIDLower, spanIDLower, err := triggerCheckout()
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0

	waitUntil(t, 30*time.Second, "correlated traces, metrics, and logs in wren-otlp-sink", func() (bool, error) {
		attempts++
		if attempts > 1 && attempts%6 == 0 {
			if tid, sid, err := triggerCheckout(); err == nil {
				traceIDLower, spanIDLower = tid, sid
			}
		}
		rawDump, err := cs.CoreV1().Services("observability").
			ProxyGet("http", "wren-otlp-sink", "4318", "/dump", nil).
			DoRaw(ctx)
		if err != nil {
			return false, err
		}
		var dump struct {
			Traces  []json.RawMessage `json:"traces"`
			Metrics []json.RawMessage `json:"metrics"`
			Logs    []json.RawMessage `json:"logs"`
		}
		if err := json.Unmarshal(rawDump, &dump); err != nil {
			return false, err
		}
		if len(dump.Traces) == 0 || len(dump.Metrics) == 0 || len(dump.Logs) == 0 {
			return false, fmt.Errorf("signals received: traces=%d metrics=%d logs=%d", len(dump.Traces), len(dump.Metrics), len(dump.Logs))
		}

		tracesStr := strings.ToLower(string(rawDump))

		// Verify parent span (phoenix-api), child span (phoenix-payments with parentSpanId),
		// correlated log, checkout metric, and resource enrichment.
		if !strings.Contains(tracesStr, traceIDLower) {
			return false, fmt.Errorf("trace_id %s not found in sink dump", traceIDLower)
		}
		if !strings.Contains(tracesStr, "phoenix-api") || !strings.Contains(tracesStr, "phoenix-payments") {
			return false, fmt.Errorf("missing phoenix-api or phoenix-payments in sink dump")
		}
		if !strings.Contains(tracesStr, `"parentspanid":"`+spanIDLower+`"`) && !strings.Contains(tracesStr, `"parentspanid": "`+spanIDLower+`"`) {
			return false, fmt.Errorf("child span missing parentSpanId=%s", spanIDLower)
		}
		if !strings.Contains(tracesStr, "phoenix.checkout.requests") {
			return false, fmt.Errorf("metric phoenix.checkout.requests not found in sink dump")
		}
		if !strings.Contains(tracesStr, "deployment.environment.name") || !strings.Contains(tracesStr, "production") {
			return false, fmt.Errorf("resource enrichment deployment.environment.name=production missing")
		}

		// Verify correlated log record carries the same traceId.
		logsFound := false
		for _, l := range dump.Logs {
			if strings.Contains(strings.ToLower(string(l)), traceIDLower) {
				logsFound = true
				break
			}
		}
		if !logsFound {
			return false, fmt.Errorf("no log record correlated with trace_id %s", traceIDLower)
		}
		return true, nil
	})
}

func Test03_PIIRedactedAcrossSignals(t *testing.T) {
	cs := newClientset(t)
	ctx := context.Background()

	rawDump, err := cs.CoreV1().Services("observability").
		ProxyGet("http", "wren-otlp-sink", "4318", "/dump", nil).
		DoRaw(ctx)
	if err != nil {
		t.Fatalf("GET wren-otlp-sink /dump: %v", err)
	}
	text := string(rawDump)
	if !strings.Contains(text, "phoenix-api") {
		t.Fatal("wren-otlp-sink has no exported telemetry yet")
	}
	if strings.Contains(text, "alice@example.com") {
		t.Fatal("PII leak detected: raw customer.email alice@example.com found in exported telemetry")
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatal("expected redacted customer.email value [REDACTED] in exported telemetry")
	}
}
