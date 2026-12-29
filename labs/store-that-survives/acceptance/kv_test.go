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
	bin := filepath.Join(t.TempDir(), "wren-kv")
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

func startKV(t *testing.T, bin, dataDir string) (string, *exec.Cmd) {
	t.Helper()
	addr := freeAddr(t)
	cmd := exec.Command(bin, "--addr", addr, "--data-dir", dataDir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start wren-kv: %v", err)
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
	t.Fatalf("wren-kv did not become healthy on %s (stderr: %s)", baseURL, stderr.String())
	return "", nil
}

func kvPut(t *testing.T, client *http.Client, baseURL, key, val string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, baseURL+"/kv/"+key, strings.NewReader(val))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("PUT %s: %v", key, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT %s: status %d", key, resp.StatusCode)
	}
}

func kvGet(t *testing.T, client *http.Client, baseURL, key string) (int, string) {
	t.Helper()
	resp, err := client.Get(baseURL + "/kv/" + key)
	if err != nil {
		t.Fatalf("GET %s: %v", key, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, string(body)
}

func kvDelete(t *testing.T, client *http.Client, baseURL, key string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, baseURL+"/kv/"+key, nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("DELETE %s: %v", key, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE %s: status %d", key, resp.StatusCode)
	}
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

func Test02_DurabilityAcrossSIGKILL(t *testing.T) {
	bin := buildBinary(t)
	dataDir := t.TempDir()
	client := newHTTPClient()

	baseURL, cmd := startKV(t, bin, dataDir)
	kvPut(t, client, baseURL, "k1", "v1")
	kvPut(t, client, baseURL, "k2", "v2")
	kvDelete(t, client, baseURL, "k2")
	kvPut(t, client, baseURL, "k3", "v3")

	// Simulate hard crash via SIGKILL.
	_ = cmd.Process.Kill()
	_ = cmd.Wait()

	// Restart on the same dataDir and verify committed writes and delete survived.
	baseURL2, _ := startKV(t, bin, dataDir)
	if code, val := kvGet(t, client, baseURL2, "k1"); code != http.StatusOK || val != "v1" {
		t.Fatalf("k1 after SIGKILL: code=%d val=%q", code, val)
	}
	if code, val := kvGet(t, client, baseURL2, "k3"); code != http.StatusOK || val != "v3" {
		t.Fatalf("k3 after SIGKILL: code=%d val=%q", code, val)
	}
	if code, _ := kvGet(t, client, baseURL2, "k2"); code != http.StatusNotFound {
		t.Fatalf("k2 after SIGKILL: expected 404, got %d", code)
	}
}

func Test03_CRC32TornTailRecovery(t *testing.T) {
	bin := buildBinary(t)
	dataDir := t.TempDir()
	client := newHTTPClient()

	baseURL, cmd := startKV(t, bin, dataDir)
	kvPut(t, client, baseURL, "alpha", "one")
	kvPut(t, client, baseURL, "beta", "two")
	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = cmd.Wait()

	// Append 11 corrupt trailing bytes to wal.log to simulate a torn write.
	walPath := filepath.Join(dataDir, "wal.log")
	f, err := os.OpenFile(walPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open wal.log: %v", err)
	}
	_, _ = f.Write([]byte{0xba, 0xad, 0xf0, 0x0d, 0x01, 0x00, 0x00, 0x00, 0x09, 0x11, 0x22})
	_ = f.Close()

	// Restart must recover cleanly without losing alpha/beta, and accept new writes.
	baseURL2, cmd2 := startKV(t, bin, dataDir)
	if code, val := kvGet(t, client, baseURL2, "alpha"); code != http.StatusOK || val != "one" {
		t.Fatalf("alpha after torn tail: code=%d val=%q", code, val)
	}
	if code, val := kvGet(t, client, baseURL2, "beta"); code != http.StatusOK || val != "two" {
		t.Fatalf("beta after torn tail: code=%d val=%q", code, val)
	}
	kvPut(t, client, baseURL2, "gamma", "three")
	_ = cmd2.Process.Signal(syscall.SIGTERM)
	_ = cmd2.Wait()

	baseURL3, _ := startKV(t, bin, dataDir)
	if code, val := kvGet(t, client, baseURL3, "gamma"); code != http.StatusOK || val != "three" {
		t.Fatalf("gamma after second restart: code=%d val=%q", code, val)
	}
}

func Test04_AtomicSnapshotAndWALCompaction(t *testing.T) {
	bin := buildBinary(t)
	dataDir := t.TempDir()
	client := newHTTPClient()

	baseURL, cmd := startKV(t, bin, dataDir)
	for i := range 20 {
		kvPut(t, client, baseURL, fmt.Sprintf("key-%02d", i), fmt.Sprintf("value-%02d", i))
	}

	walPath := filepath.Join(dataDir, "wal.log")
	beforeInfo, err := os.Stat(walPath)
	if err != nil || beforeInfo.Size() == 0 {
		t.Fatalf("expected non-empty wal.log before snapshot, err=%v size=%d", err, beforeInfo.Size())
	}

	resp, err := client.Post(baseURL+"/snapshot", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /snapshot: %v", err)
	}
	var snapResp map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&snapResp)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /snapshot status %d", resp.StatusCode)
	}

	afterInfo, err := os.Stat(walPath)
	if err != nil || afterInfo.Size() != 0 {
		t.Fatalf("expected wal.log truncated to 0 bytes after snapshot, err=%v size=%d", err, afterInfo.Size())
	}
	if _, err := os.Stat(filepath.Join(dataDir, "snapshot.json")); err != nil {
		t.Fatalf("expected snapshot.json to exist: %v", err)
	}

	// Hard crash and restart: all 20 keys must reload from snapshot.json.
	_ = cmd.Process.Kill()
	_ = cmd.Wait()

	baseURL2, _ := startKV(t, bin, dataDir)
	for i := range 20 {
		k := fmt.Sprintf("key-%02d", i)
		want := fmt.Sprintf("value-%02d", i)
		if code, got := kvGet(t, client, baseURL2, k); code != http.StatusOK || got != want {
			t.Fatalf("after snapshot restart %s: code=%d got=%q want=%q", k, code, got, want)
		}
	}
}

func Test05_ConcurrentClientsAndGracefulShutdown(t *testing.T) {
	bin := buildBinary(t)
	dataDir := t.TempDir()

	baseURL, cmd := startKV(t, bin, dataDir)

	var wg sync.WaitGroup
	for g := range 10 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			c := newHTTPClient()
			k := fmt.Sprintf("conc-%d", id)
			v := fmt.Sprintf("val-%d", id)
			kvPut(t, c, baseURL, k, v)
			code, got := kvGet(t, c, baseURL, k)
			if code != http.StatusOK || got != v {
				t.Errorf("concurrent read %s: code=%d got=%q want=%q", k, code, got, v)
			}
		}(g)
	}
	wg.Wait()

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
		t.Fatal("timed out waiting for wren-kv graceful shutdown on SIGTERM")
	}
}
