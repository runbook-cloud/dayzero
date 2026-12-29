package acceptance

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type statusResp struct {
	CircuitState        string `json:"circuit_state"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	UpstreamCalls       int64  `json:"upstream_calls"`
	RateLimited         int64  `json:"rate_limited"`
	CircuitRejected     int64  `json:"circuit_rejected"`
	Retried             int64  `json:"retried"`
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
}

func workDir(t *testing.T) string {
	t.Helper()
	wd := os.Getenv("DAYZERO_WORK_DIR")
	if wd == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set")
	}
	return wd
}

func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "wren-edge")
	cmd := exec.Command("go", "build", "-race", "-o", bin, ".")
	cmd.Dir = workDir(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build -race failed: %v\n%s", err, string(out))
	}
	return bin
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func startProxy(t *testing.T, bin, upstream string, extraArgs ...string) (string, *exec.Cmd) {
	t.Helper()
	addr := freeAddr(t)
	args := append([]string{"--addr", addr, "--upstream", upstream}, extraArgs...)
	cmd := exec.Command(bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start wren-edge: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				_ = cmd.Process.Kill()
			}
		}
	})

	client := newHTTPClient()
	baseURL := "http://" + addr
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return baseURL, cmd
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("wren-edge did not become healthy on %s (stderr: %s)", baseURL, stderr.String())
	return "", nil
}

func getStatus(t *testing.T, baseURL string) statusResp {
	t.Helper()
	client := newHTTPClient()
	resp, err := client.Get(baseURL + "/status")
	if err != nil {
		t.Fatalf("GET /status: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var st statusResp
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatalf("decode /status: %v", err)
	}
	return st
}

func Test01_BuildAndRaceUnitTests(t *testing.T) {
	_ = buildBinary(t)
	cmd := exec.Command("go", "test", "-race", "-count=1", "./...")
	cmd.Dir = workDir(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go test -race failed: %v\n%s", err, string(out))
	}
}

func Test02_ForwardingAndIdempotentRetries(t *testing.T) {
	bin := buildBinary(t)

	var getCalls, postCalls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			n := getCalls.Add(1)
			if n <= 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("recovered\n"))
			return
		}
		if r.Method == http.MethodPost {
			postCalls.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	baseURL, _ := startProxy(t, bin, upstream.URL, "--max-retries", "2", "--rate-rps", "100", "--rate-burst", "100", "--cb-threshold", "10")
	client := newHTTPClient()

	// GET must retry 2 times on 503 and return 200 on 3rd attempt.
	resp, err := client.Get(baseURL + "/items")
	if err != nil {
		t.Fatalf("GET /items: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "recovered" {
		t.Fatalf("expected 200 recovered after retries, got status=%d body=%q", resp.StatusCode, string(body))
	}
	if got := getCalls.Load(); got != 3 {
		t.Fatalf("expected 3 GET attempts to upstream, got %d", got)
	}

	// POST must NEVER be retried on 503.
	pResp, err := client.Post(baseURL+"/orders", "application/json", strings.NewReader(`{"id":"ord-1"}`))
	if err != nil {
		t.Fatalf("POST /orders: %v", err)
	}
	_, _ = io.Copy(io.Discard, pResp.Body)
	_ = pResp.Body.Close()
	if pResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on failed POST, got %d", pResp.StatusCode)
	}
	if got := postCalls.Load(); got != 1 {
		t.Fatalf("POST must never be retried: expected strictly 1 upstream call, got %d", got)
	}
}

func Test03_TokenBucketRateLimiting(t *testing.T) {
	bin := buildBinary(t)

	var upCalls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upCalls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong\n"))
	}))
	defer upstream.Close()

	baseURL, _ := startProxy(t, bin, upstream.URL, "--rate-rps", "1", "--rate-burst", "2", "--max-retries", "0")
	client := newHTTPClient()

	okCount := 0
	rlCount := 0
	for range 5 {
		req, _ := http.NewRequest(http.MethodGet, baseURL+"/ping", nil)
		req.Header.Set("X-Client-ID", "client-a")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /ping: %v", err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			okCount++
		case http.StatusTooManyRequests:
			if resp.Header.Get("Retry-After") == "" {
				t.Fatal("expected non-empty Retry-After header on 429")
			}
			rlCount++
		}
	}
	if okCount != 2 || rlCount != 3 {
		t.Fatalf("expected 2 allowed + 3 rate-limited for client-a, got ok=%d rl=%d", okCount, rlCount)
	}

	// Independent client-b must still be allowed immediately.
	reqB, _ := http.NewRequest(http.MethodGet, baseURL+"/ping", nil)
	reqB.Header.Set("X-Client-ID", "client-b")
	respB, err := client.Do(reqB)
	if err != nil {
		t.Fatalf("GET /ping client-b: %v", err)
	}
	_, _ = io.Copy(io.Discard, respB.Body)
	_ = respB.Body.Close()
	if respB.StatusCode != http.StatusOK {
		t.Fatalf("expected client-b 200 OK, got %d", respB.StatusCode)
	}
	if got := upCalls.Load(); got != 3 {
		t.Fatalf("expected upstream to receive only 3 non-rate-limited calls, got %d", got)
	}
}

func Test04_CircuitBreakerTripOpenAndHalfOpenRecovery(t *testing.T) {
	bin := buildBinary(t)

	var failUpstream atomic.Bool
	failUpstream.Store(true)
	var upCalls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upCalls.Add(1)
		if failUpstream.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("healthy\n"))
	}))
	defer upstream.Close()

	baseURL, _ := startProxy(t, bin, upstream.URL,
		"--max-retries", "0",
		"--cb-threshold", "3",
		"--cb-open-duration", "250ms",
		"--rate-rps", "100",
		"--rate-burst", "100",
	)
	client := newHTTPClient()

	// 3 failing requests trip the breaker to open.
	for range 3 {
		resp, err := client.Get(baseURL + "/check")
		if err != nil {
			t.Fatalf("GET /check: %v", err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}

	st := getStatus(t, baseURL)
	if st.CircuitState != "open" {
		t.Fatalf("expected circuit_state=open after 3 failures, got %+v", st)
	}

	// 4th request must fast-fail with 503 WITHOUT calling upstream.
	callsBefore := upCalls.Load()
	resp, err := client.Get(baseURL + "/check")
	if err != nil {
		t.Fatalf("GET /check while open: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 fast-fail while circuit open, got %d", resp.StatusCode)
	}
	if upCalls.Load() != callsBefore {
		t.Fatalf("expected upstream not to be called while circuit open (before=%d after=%d)", callsBefore, upCalls.Load())
	}

	// Wait for half-open window, restore upstream, and verify circuit closes.
	time.Sleep(300 * time.Millisecond)
	failUpstream.Store(false)

	recResp, err := client.Get(baseURL + "/check")
	if err != nil {
		t.Fatalf("GET /check half-open probe: %v", err)
	}
	_, _ = io.Copy(io.Discard, recResp.Body)
	_ = recResp.Body.Close()
	if recResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on half-open probe, got %d", recResp.StatusCode)
	}

	stAfter := getStatus(t, baseURL)
	if stAfter.CircuitState != "closed" {
		t.Fatalf("expected circuit_state=closed after recovery, got %+v", stAfter)
	}
}

func Test05_GracefulShutdown(t *testing.T) {
	bin := buildBinary(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	_, cmd := startProxy(t, bin, upstream.URL)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean exit 0 on SIGTERM, got: %v", err)
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("timed out waiting for wren-edge graceful shutdown on SIGTERM")
	}
}
