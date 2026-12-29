package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type jobStatus struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
	Error    string `json:"error"`
}

type statsResp struct {
	Workers      int   `json:"workers"`
	QueueSize    int   `json:"queue_size"`
	InFlight     int64 `json:"in_flight"`
	PeakInFlight int64 `json:"peak_in_flight"`
	Queued       int   `json:"queued"`
	Succeeded    int64 `json:"succeeded"`
	DeadLetter   int64 `json:"dead_letter"`
	Rejected     int64 `json:"rejected"`
	Goroutines   int   `json:"goroutines"`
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
	bin := filepath.Join(t.TempDir(), "wren-jobs")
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

func startServer(t *testing.T, bin string, extraArgs ...string) (string, *exec.Cmd) {
	t.Helper()
	addr := freeAddr(t)
	args := append([]string{"--addr", addr}, extraArgs...)
	cmd := exec.Command(bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start wren-jobs: %v", err)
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

	baseURL := "http://" + addr
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return baseURL, cmd
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("wren-jobs did not become healthy on %s (stderr: %s)", baseURL, stderr.String())
	return "", nil
}

func postJob(baseURL, id string, durationMS, failAttempts int) (int, error) {
	body, _ := json.Marshal(map[string]interface{}{
		"id":            id,
		"duration_ms":   durationMS,
		"fail_attempts": failAttempts,
	})
	resp, err := http.Post(baseURL+"/jobs", "application/json", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

func getStats(t *testing.T, baseURL string) statsResp {
	t.Helper()
	resp, err := http.Get(baseURL + "/stats")
	if err != nil {
		t.Fatalf("GET /stats: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var st statsResp
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatalf("decode /stats: %v", err)
	}
	return st
}

func waitJobDone(t *testing.T, baseURL, id string, timeout time.Duration) jobStatus {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(baseURL + "/jobs/" + id)
		if err == nil {
			var st jobStatus
			_ = json.NewDecoder(resp.Body).Decode(&st)
			_ = resp.Body.Close()
			if st.Status == "succeeded" || st.Status == "dead_letter" {
				return st
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s to finish", id)
	return jobStatus{}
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

func Test02_BoundedConcurrencyAndBackpressure(t *testing.T) {
	bin := buildBinary(t)
	baseURL, _ := startServer(t, bin, "--workers", "2", "--queue-size", "2", "--job-timeout", "2s", "--max-retries", "0")

	var mu sync.Mutex
	var acceptedIDs []string
	rejected := 0

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("burst-%d", idx)
			code, err := postJob(baseURL, id, 120, 0)
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			switch code {
			case http.StatusAccepted:
				acceptedIDs = append(acceptedIDs, id)
			case http.StatusTooManyRequests:
				rejected++
			}
		}(i)
	}
	wg.Wait()

	if len(acceptedIDs) == 0 {
		t.Fatal("expected some jobs to be accepted (202)")
	}
	if rejected == 0 {
		t.Fatal("expected backpressure 429 Too Many Requests under 20-job burst against workers=2 queue=2")
	}

	for _, id := range acceptedIDs {
		st := waitJobDone(t, baseURL, id, 5*time.Second)
		if st.Status != "succeeded" {
			t.Fatalf("accepted job %s ended in status %q (want succeeded)", id, st.Status)
		}
	}

	stats := getStats(t, baseURL)
	if stats.PeakInFlight < 1 || stats.PeakInFlight > 2 {
		t.Fatalf("expected 1 <= peak_in_flight <= 2, got %d", stats.PeakInFlight)
	}
	if stats.Rejected < 1 {
		t.Fatalf("expected stats.rejected >= 1, got %d", stats.Rejected)
	}
}

func Test03_TimeoutRetriesAndDeadLetter(t *testing.T) {
	bin := buildBinary(t)
	baseURL, _ := startServer(t, bin, "--workers", "2", "--queue-size", "4", "--job-timeout", "80ms", "--max-retries", "2", "--backoff", "10ms")

	if code, err := postJob(baseURL, "retry-ok", 10, 1); err != nil || code != http.StatusAccepted {
		t.Fatalf("post retry-ok: code=%d err=%v", code, err)
	}
	if code, err := postJob(baseURL, "timeout-dlq", 300, 0); err != nil || code != http.StatusAccepted {
		t.Fatalf("post timeout-dlq: code=%d err=%v", code, err)
	}

	stOK := waitJobDone(t, baseURL, "retry-ok", 5*time.Second)
	if stOK.Status != "succeeded" || stOK.Attempts != 2 {
		t.Fatalf("expected retry-ok succeeded in 2 attempts, got %+v", stOK)
	}

	stDLQ := waitJobDone(t, baseURL, "timeout-dlq", 5*time.Second)
	if stDLQ.Status != "dead_letter" || stDLQ.Attempts != 3 {
		t.Fatalf("expected timeout-dlq dead_letter after 3 attempts, got %+v", stDLQ)
	}

	resp, err := http.Get(baseURL + "/dead-letters")
	if err != nil {
		t.Fatalf("GET /dead-letters: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var dlqs []jobStatus
	if err := json.NewDecoder(resp.Body).Decode(&dlqs); err != nil {
		t.Fatalf("decode /dead-letters: %v", err)
	}
	found := false
	for _, d := range dlqs {
		if d.ID == "timeout-dlq" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected timeout-dlq in /dead-letters, got %+v", dlqs)
	}
}

func Test04_PprofAndGracefulShutdownDrain(t *testing.T) {
	bin := buildBinary(t)
	baseURL, cmd := startServer(t, bin, "--workers", "2", "--queue-size", "8", "--job-timeout", "1s", "--max-retries", "0")

	// Verify pprof goroutine and heap endpoints are live.
	resp, err := http.Get(baseURL + "/debug/pprof/goroutine?debug=1")
	if err != nil {
		t.Fatalf("GET /debug/pprof/goroutine: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "goroutine profile:") {
		t.Fatalf("unexpected /debug/pprof/goroutine response: status=%d body=%q", resp.StatusCode, string(body[:min(len(body), 120)]))
	}

	hResp, err := http.Get(baseURL + "/debug/pprof/heap")
	if err != nil {
		t.Fatalf("GET /debug/pprof/heap: %v", err)
	}
	_, _ = io.Copy(io.Discard, hResp.Body)
	_ = hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected /debug/pprof/heap status: %d", hResp.StatusCode)
	}

	// Submit jobs and immediately trigger SIGTERM to verify graceful drain exits 0 cleanly.
	for i := range 4 {
		if code, err := postJob(baseURL, fmt.Sprintf("drain-%d", i), 80, 0); err != nil || code != http.StatusAccepted {
			t.Fatalf("post drain-%d: code=%d err=%v", i, code, err)
		}
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean exit 0 on SIGTERM drain, got: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("timed out waiting for wren-jobs graceful shutdown on SIGTERM")
	}
}
