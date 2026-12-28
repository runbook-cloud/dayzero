package acceptance_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

type fleetReport struct {
	CheckedAt string          `json:"checked_at"`
	Summary   reportSummary   `json:"summary"`
	Clusters  []clusterResult `json:"clusters"`
}

type reportSummary struct {
	Total      int   `json:"total"`
	Healthy    int   `json:"healthy"`
	Unhealthy  int   `json:"unhealthy"`
	DurationMS int64 `json:"duration_ms"`
}

type clusterResult struct {
	Name          string `json:"name"`
	Healthy       bool   `json:"healthy"`
	Status        string `json:"status"`
	LatencyMS     int64  `json:"latency_ms"`
	APIReady      bool   `json:"api_ready"`
	ServerVersion string `json:"server_version"`
	Error         string `json:"error"`
}

var (
	binBuildOnce sync.Once
	binDir       string
	binPath      string
	binBuildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		_ = os.RemoveAll(binDir)
	}
	os.Exit(code)
}

func requireWorkDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("DAYZERO_WORK_DIR")
	if dir == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set; run tests via make check LAB=fleet-health")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("DAYZERO_WORK_DIR %q is not an accessible directory: %v", dir, err)
	}
	return dir
}

func requireFleetKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=fleet-health first")
	}
	absKC, err := filepath.Abs(kc)
	if err != nil {
		t.Fatalf("failed to resolve DAYZERO_KUBECONFIG %q: %v", kc, err)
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

func ensureBuiltBinary(t *testing.T) string {
	t.Helper()
	workDir := requireWorkDir(t)
	binBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "dayzero-fleet-health-bin-*")
		if err != nil {
			binBuildErr = fmt.Errorf("create temp dir for binary: %w", err)
			return
		}
		binDir = dir
		target := filepath.Join(dir, "wren-health")
		cmd := exec.Command("go", "build", "-race", "-o", target, "./cmd/wren-health")
		cmd.Dir = workDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			binBuildErr = fmt.Errorf("go build -race ./cmd/wren-health failed: %v\n%s", err, string(out))
			return
		}
		binPath = target
	})
	if binBuildErr != nil {
		t.Fatalf("%v", binBuildErr)
	}
	return binPath
}

func baseChildEnv(extra map[string]string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "KUBECONFIG" || k == "KUBECACHEDIR" {
			continue
		}
		if _, override := extra[k]; override {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

func runBinary(t *testing.T, bin string, envOverrides map[string]string, args ...string) (int, string, string, time.Duration) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = baseChildEnv(envOverrides)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start)
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("failed to execute %s: %v", bin, err)
		}
	}
	if strings.Contains(stderr.String(), "WARNING: DATA RACE") {
		t.Fatalf("data race detected during execution:\n%s", stderr.String())
	}
	return code, stdout.String(), stderr.String(), elapsed
}

type testPKI struct {
	caPEM      []byte
	serverCert tls.Certificate
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "dayzero-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create CA cert: %v", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("parse CA cert: %v", err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create server cert: %v", err)
	}
	srvKeyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		t.Fatalf("marshal server key: %v", err)
	}
	srvCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER})
	srvKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: srvKeyDER})
	tlsCert, err := tls.X509KeyPair(srvCertPEM, srvKeyPEM)
	if err != nil {
		t.Fatalf("load server key pair: %v", err)
	}
	return &testPKI{caPEM: caPEM, serverCert: tlsCert}
}

func startMockK8sServer(t *testing.T, pki *testPKI, handler http.Handler) *httptest.Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.Listener = ln
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{pki.serverCert},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

type blackholeServer struct {
	url      string
	accepted chan struct{}
}

func startBlackholeServer(t *testing.T) *blackholeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen blackhole: %v", err)
	}
	bh := &blackholeServer{
		url:      "https://" + ln.Addr().String(),
		accepted: make(chan struct{}, 16),
	}
	var mu sync.Mutex
	var conns []net.Conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
			select {
			case bh.accepted <- struct{}{}:
			default:
			}
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
	})
	return bh
}

type kcEntry struct {
	name   string
	server string
}

func writeTestKubeconfig(t *testing.T, path string, caPEM []byte, entries []kcEntry) string {
	t.Helper()
	caB64 := base64.StdEncoding.EncodeToString(caPEM)
	var b strings.Builder
	b.WriteString("apiVersion: v1\nkind: Config\nclusters:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "  - name: %s\n    cluster:\n      certificate-authority-data: %s\n      server: %s\n", e.name, caB64, e.server)
	}
	b.WriteString("contexts:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "  - name: %s\n    context:\n      cluster: %s\n      user: %s\n", e.name, e.name, e.name)
	}
	if len(entries) > 0 {
		fmt.Fprintf(&b, "current-context: %s\n", entries[0].name)
	}
	b.WriteString("users:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "  - name: %s\n    user:\n      token: test-token\n", e.name)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir for kubeconfig: %v", err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatalf("write kubeconfig %q: %v", path, err)
	}
	return path
}

func healthyMockHandler(version string, delay time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			if delay > 0 {
				select {
				case <-time.After(delay):
				case <-r.Context().Done():
					return
				}
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		case "/version":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"gitVersion":%q}`, version)
		default:
			http.NotFound(w, r)
		}
	})
}

func parseReport(t *testing.T, stdout, stderr string) fleetReport {
	t.Helper()
	var rep fleetReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("expected valid JSON report on stdout, got parse error: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	return rep
}

func parsePromText(t *testing.T, raw string) map[string]*dto.MetricFamily {
	t.Helper()
	parser := expfmt.NewTextParser(model.UTF8Validation)
	fams, err := parser.TextToMetricFamilies(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("failed to parse Prometheus text exposition: %v\nraw:\n%s", err, raw)
	}
	return fams
}

func findMetric(fam *dto.MetricFamily, wantLabels map[string]string) *dto.Metric {
	if fam == nil {
		return nil
	}
	for _, m := range fam.GetMetric() {
		matched := true
		for k, v := range wantLabels {
			found := false
			for _, lp := range m.GetLabel() {
				if lp.GetName() == k && lp.GetValue() == v {
					found = true
					break
				}
			}
			if !found {
				matched = false
				break
			}
		}
		if matched {
			return m
		}
	}
	return nil
}

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free loopback port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func Test01_BuildAndRaceClean(t *testing.T) {
	workDir := requireWorkDir(t)

	outBin := filepath.Join(t.TempDir(), "wren-health")
	buildCmd := exec.Command("go", "build", "-race", "-o", outBin, "./cmd/wren-health")
	buildCmd.Dir = workDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("expected ./cmd/wren-health to build cleanly with -race, got error: %v\n%s", err, string(out))
	}

	testCmd := exec.Command("go", "test", "-race", "-count=1", "./...")
	testCmd.Dir = workDir
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("expected go test -race ./... in workspace to pass, got error: %v\n%s", err, string(out))
	}
}

func Test02_LiveFleetHealthyJSON(t *testing.T) {
	bin := ensureBuiltBinary(t)
	kc := requireFleetKubeconfig(t)

	code, stdout, stderr, _ := runBinary(t, bin, nil, "--kubeconfig", kc, "--timeout", "10s", "--concurrency", "4")
	if code != 0 {
		t.Fatalf("expected exit code 0 for healthy live fleet, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	rep := parseReport(t, stdout, stderr)
	if _, err := time.Parse(time.RFC3339, rep.CheckedAt); err != nil {
		t.Errorf("expected checked_at in RFC3339 format, got %q (%v)", rep.CheckedAt, err)
	}
	if rep.Summary.Total < 3 {
		t.Fatalf("expected at least 3 live fleet clusters, got total=%d", rep.Summary.Total)
	}
	if rep.Summary.Healthy != rep.Summary.Total || rep.Summary.Unhealthy != 0 {
		t.Errorf("expected summary healthy=%d unhealthy=0, got healthy=%d unhealthy=%d",
			rep.Summary.Total, rep.Summary.Healthy, rep.Summary.Unhealthy)
	}
	if rep.Summary.DurationMS < 0 {
		t.Errorf("expected non-negative summary.duration_ms, got %d", rep.Summary.DurationMS)
	}
	if len(rep.Clusters) != rep.Summary.Total {
		t.Fatalf("expected len(clusters)=%d to match summary.total=%d", len(rep.Clusters), rep.Summary.Total)
	}

	names := make([]string, len(rep.Clusters))
	byName := make(map[string]clusterResult, len(rep.Clusters))
	for i, c := range rep.Clusters {
		names[i] = c.Name
		byName[c.Name] = c
		if !c.Healthy || c.Status != "healthy" {
			t.Errorf("cluster %q: expected healthy=true status=\"healthy\", got healthy=%v status=%q error=%q",
				c.Name, c.Healthy, c.Status, c.Error)
		}
		if !c.APIReady {
			t.Errorf("cluster %q: expected api_ready=true, got false", c.Name)
		}
		if c.ServerVersion == "" {
			t.Errorf("cluster %q: expected non-empty server_version", c.Name)
		}
		if c.LatencyMS <= 0 {
			t.Errorf("cluster %q: expected positive latency_ms for live cluster, got %d", c.Name, c.LatencyMS)
		}
		if c.Error != "" {
			t.Errorf("cluster %q: expected empty error when healthy, got %q", c.Name, c.Error)
		}
	}

	if !sort.StringsAreSorted(names) {
		t.Errorf("expected clusters sorted lexicographically by name, got %v", names)
	}

	for _, required := range []string{"ledger-ap-south", "ledger-eu-west", "ledger-us-east"} {
		if _, ok := byName[required]; !ok {
			t.Errorf("expected live fleet cluster %q in output, got clusters %v", required, names)
		}
	}
}

func Test03_ConcurrencyLimitAndParallelism(t *testing.T) {
	bin := ensureBuiltBinary(t)
	pki := newTestPKI(t)

	var activeClusters atomic.Int32
	var maxActiveClusters atomic.Int32
	var timeMu sync.Mutex
	var firstReq time.Time
	var lastReq time.Time

	entries := make([]kcEntry, 0, 6)
	for i := 1; i <= 6; i++ {
		var inFlightForCluster atomic.Int32
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			now := time.Now()
			timeMu.Lock()
			if firstReq.IsZero() || now.Before(firstReq) {
				firstReq = now
			}
			timeMu.Unlock()

			switch r.URL.Path {
			case "/readyz":
				if inFlightForCluster.Add(1) == 1 {
					cur := activeClusters.Add(1)
					for {
						prev := maxActiveClusters.Load()
						if cur <= prev || maxActiveClusters.CompareAndSwap(prev, cur) {
							break
						}
					}
				}
				defer func() {
					if inFlightForCluster.Add(-1) == 0 {
						activeClusters.Add(-1)
					}
					done := time.Now()
					timeMu.Lock()
					if done.After(lastReq) {
						lastReq = done
					}
					timeMu.Unlock()
				}()
				select {
				case <-time.After(250 * time.Millisecond):
				case <-r.Context().Done():
					return
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("ok"))
			case "/version":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"gitVersion":"v1.36.8"}`))
				done := time.Now()
				timeMu.Lock()
				if done.After(lastReq) {
					lastReq = done
				}
				timeMu.Unlock()
			default:
				http.NotFound(w, r)
			}
		})
		srv := startMockK8sServer(t, pki, handler)
		entries = append(entries, kcEntry{
			name:   fmt.Sprintf("cluster-%d", i),
			server: srv.URL,
		})
	}

	kc := writeTestKubeconfig(t, filepath.Join(t.TempDir(), "kubeconfig"), pki.caPEM, entries)
	code, stdout, stderr, _ := runBinary(t, bin, nil, "--kubeconfig", kc, "--concurrency", "2", "--timeout", "3s")
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	rep := parseReport(t, stdout, stderr)
	if rep.Summary.Total != 6 || rep.Summary.Healthy != 6 {
		t.Fatalf("expected 6/6 healthy clusters, got %d/%d", rep.Summary.Healthy, rep.Summary.Total)
	}

	peak := maxActiveClusters.Load()
	if peak > 2 {
		t.Errorf("expected peak concurrent cluster checks <= 2 with --concurrency 2, observed %d", peak)
	}
	if peak < 2 {
		t.Errorf("expected peak concurrent cluster checks >= 2 (parallel execution), observed %d", peak)
	}
	checkSpan := lastReq.Sub(firstReq)
	if checkSpan >= 1300*time.Millisecond {
		t.Errorf("expected 6 clusters at 250ms with --concurrency 2 to complete checks in < 1.3s, observed span %v", checkSpan)
	}
	if rep.Summary.DurationMS >= 1300 {
		t.Errorf("expected summary.duration_ms < 1300ms for parallel execution, got %dms", rep.Summary.DurationMS)
	}
}

func Test04_HungClusterDoesNotDelayRest(t *testing.T) {
	bin := ensureBuiltBinary(t)
	pki := newTestPKI(t)

	fastA := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))
	fastB := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))
	hung := startBlackholeServer(t)

	kc := writeTestKubeconfig(t, filepath.Join(t.TempDir(), "kubeconfig"), pki.caPEM, []kcEntry{
		{name: "fast-a", server: fastA.URL},
		{name: "fast-b", server: fastB.URL},
		{name: "hung-c", server: hung.url},
	})

	code, stdout, stderr, elapsed := runBinary(t, bin, nil, "--kubeconfig", kc, "--timeout", "800ms", "--concurrency", "4")
	if code != 1 {
		t.Fatalf("expected exit code 1 when one cluster times out, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if elapsed >= 2200*time.Millisecond {
		t.Errorf("expected run with --timeout 800ms to finish in < 2.2s, took %v", elapsed)
	}

	rep := parseReport(t, stdout, stderr)
	if rep.Summary.Total != 3 || rep.Summary.Healthy != 2 || rep.Summary.Unhealthy != 1 {
		t.Fatalf("expected summary total=3 healthy=2 unhealthy=1, got %+v", rep.Summary)
	}

	byName := make(map[string]clusterResult, len(rep.Clusters))
	for _, c := range rep.Clusters {
		byName[c.Name] = c
	}

	for _, name := range []string{"fast-a", "fast-b"} {
		c, ok := byName[name]
		if !ok {
			t.Fatalf("missing cluster %q in output", name)
		}
		if !c.Healthy || c.Status != "healthy" || !c.APIReady {
			t.Errorf("cluster %q: expected healthy/api_ready=true, got %+v", name, c)
		}
		if c.LatencyMS >= 500 {
			t.Errorf("cluster %q: expected low latency unaffected by hung cluster (< 500ms), got %dms", name, c.LatencyMS)
		}
	}

	hungRes, ok := byName["hung-c"]
	if !ok {
		t.Fatal("missing hung-c in output")
	}
	if hungRes.Healthy {
		t.Errorf("hung-c: expected healthy=false, got true")
	}
	if hungRes.Status != "timeout" {
		t.Errorf("hung-c: expected status=\"timeout\", got %q (error=%q)", hungRes.Status, hungRes.Error)
	}
	if hungRes.APIReady {
		t.Errorf("hung-c: expected api_ready=false, got true")
	}
	if hungRes.Error == "" {
		t.Errorf("hung-c: expected non-empty error message")
	}
}

func Test05_ContextFilterAndExitCodes(t *testing.T) {
	bin := ensureBuiltBinary(t)
	pki := newTestPKI(t)

	srvA := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))
	srvB := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))
	srvC := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))

	kc := writeTestKubeconfig(t, filepath.Join(t.TempDir(), "kubeconfig"), pki.caPEM, []kcEntry{
		{name: "alpha", server: srvA.URL},
		{name: "beta", server: srvB.URL},
		{name: "gamma", server: srvC.URL},
	})

	// 1. --contexts filter selects only requested contexts.
	code, stdout, stderr, _ := runBinary(t, bin, nil, "--kubeconfig", kc, "--contexts", "gamma,alpha")
	if code != 0 {
		t.Fatalf("expected exit 0 for --contexts gamma,alpha, got %d\nstderr:\n%s", code, stderr)
	}
	rep := parseReport(t, stdout, stderr)
	if rep.Summary.Total != 2 || len(rep.Clusters) != 2 {
		t.Fatalf("expected 2 filtered clusters, got total=%d len=%d", rep.Summary.Total, len(rep.Clusters))
	}
	if rep.Clusters[0].Name != "alpha" || rep.Clusters[1].Name != "gamma" {
		t.Errorf("expected sorted filtered clusters [alpha gamma], got [%s %s]", rep.Clusters[0].Name, rep.Clusters[1].Name)
	}

	// 2. Invalid flags and missing inputs must exit 2.
	invalidCases := []struct {
		name string
		args []string
	}{
		{name: "unknown context", args: []string{"--kubeconfig", kc, "--contexts", "alpha,missing"}},
		{name: "zero concurrency", args: []string{"--kubeconfig", kc, "--concurrency", "0"}},
		{name: "negative timeout", args: []string{"--kubeconfig", kc, "--timeout", "-1s"}},
		{name: "zero interval", args: []string{"--kubeconfig", kc, "--interval", "0s"}},
		{name: "missing kubeconfig file", args: []string{"--kubeconfig", filepath.Join(t.TempDir(), "does-not-exist")}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			gotCode, _, gotErr, _ := runBinary(t, bin, nil, tc.args...)
			if gotCode != 2 {
				t.Errorf("%s: expected exit code 2, got %d\nstderr:\n%s", tc.name, gotCode, gotErr)
			}
		})
	}

	// 3. Binary must NEVER fall back to $HOME/.kube/config when --kubeconfig and KUBECONFIG are unset.
	var homeHits atomic.Int32
	homeSrv := startMockK8sServer(t, pki, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		homeHits.Add(1)
		healthyMockHandler("v1.36.8", 0).ServeHTTP(w, r)
	}))
	fakeHome := t.TempDir()
	writeTestKubeconfig(t, filepath.Join(fakeHome, ".kube", "config"), pki.caPEM, []kcEntry{
		{name: "forbidden-home-ctx", server: homeSrv.URL},
	})

	code, _, stderr, _ = runBinary(t, bin, map[string]string{"HOME": fakeHome})
	if code != 2 {
		t.Errorf("expected exit code 2 when neither --kubeconfig nor KUBECONFIG is set (even if $HOME/.kube/config exists), got %d\nstderr:\n%s", code, stderr)
	}
	if homeHits.Load() != 0 {
		t.Errorf("binary contacted server from $HOME/.kube/config (%d requests); reading ~/.kube/config is forbidden", homeHits.Load())
	}

	// 4. KUBECONFIG environment variable fallback works when --kubeconfig is omitted.
	code, stdout, stderr, _ = runBinary(t, bin, map[string]string{"HOME": fakeHome, "KUBECONFIG": kc})
	if code != 0 {
		t.Fatalf("expected exit 0 using KUBECONFIG env var, got %d\nstderr:\n%s", code, stderr)
	}
	envRep := parseReport(t, stdout, stderr)
	if envRep.Summary.Total != 3 {
		t.Errorf("expected 3 clusters via KUBECONFIG env var, got %d", envRep.Summary.Total)
	}
}

func Test06_GracefulInterruptCtrlC(t *testing.T) {
	bin := ensureBuiltBinary(t)
	pki := newTestPKI(t)

	hung1 := startBlackholeServer(t)
	hung2 := startBlackholeServer(t)
	kc := writeTestKubeconfig(t, filepath.Join(t.TempDir(), "kubeconfig"), pki.caPEM, []kcEntry{
		{name: "hung-1", server: hung1.url},
		{name: "hung-2", server: hung2.url},
	})

	cmd := exec.Command(bin, "--kubeconfig", kc, "--timeout", "30s", "--concurrency", "2")
	cmd.Env = baseChildEnv(nil)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		t.Fatalf("start binary: %v", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	// Wait until the binary has started dialing a hung cluster so its signal handler is installed.
	select {
	case <-hung1.accepted:
	case <-hung2.accepted:
	case err := <-waitDone:
		t.Fatalf("binary exited prematurely before probing hung clusters: err=%v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("timed out waiting for binary to start probing hung clusters")
	}

	time.Sleep(100 * time.Millisecond)
	sigStart := time.Now()
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("send SIGINT: %v", err)
	}

	var waitErr error
	select {
	case waitErr = <-waitDone:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("binary did not exit within 2s after SIGINT")
	}

	if elapsed := time.Since(sigStart); elapsed > 2*time.Second {
		t.Errorf("expected exit within 2s after SIGINT, took %v", elapsed)
	}
	if strings.Contains(stderr.String(), "WARNING: DATA RACE") {
		t.Fatalf("data race detected on SIGINT:\n%s", stderr.String())
	}

	code := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("unexpected wait error: %v", waitErr)
		}
	}
	if code != 130 {
		t.Errorf("expected exit code 130 on SIGINT in one-shot mode, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func Test07_PrometheusMetricsExposition(t *testing.T) {
	bin := ensureBuiltBinary(t)
	pki := newTestPKI(t)

	okSrv := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))
	badSrv := startMockK8sServer(t, pki, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "api server degraded", http.StatusInternalServerError)
	}))
	timeoutSrv := startBlackholeServer(t)

	tmpDir := t.TempDir()
	kc := writeTestKubeconfig(t, filepath.Join(tmpDir, "kubeconfig"), pki.caPEM, []kcEntry{
		{name: "ok-cluster", server: okSrv.URL},
		{name: "bad-cluster", server: badSrv.URL},
		{name: "timeout-cluster", server: timeoutSrv.url},
	})
	metricsPath := filepath.Join(tmpDir, "metrics.prom")

	code, stdout, stderr, _ := runBinary(t, bin, nil,
		"--kubeconfig", kc,
		"--timeout", "500ms",
		"--concurrency", "3",
		"--metrics-out", metricsPath,
	)
	if code != 1 {
		t.Fatalf("expected exit code 1 with unhealthy/timeout clusters, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	rawBytes, err := os.ReadFile(metricsPath)
	if err != nil {
		t.Fatalf("expected metrics file at %q: %v", metricsPath, err)
	}
	raw := string(rawBytes)
	if !strings.Contains(raw, "wren_fleet_cluster_check_duration_seconds_bucket") {
		t.Errorf("expected histogram buckets metric wren_fleet_cluster_check_duration_seconds_bucket in output:\n%s", raw)
	}

	fams := parsePromText(t, raw)

	healthyFam := fams["wren_fleet_cluster_healthy"]
	if healthyFam == nil || healthyFam.GetType() != dto.MetricType_GAUGE {
		t.Fatalf("expected GAUGE metric family wren_fleet_cluster_healthy, got %v", healthyFam)
	}
	wantHealth := map[string]float64{
		"ok-cluster":      1,
		"bad-cluster":     0,
		"timeout-cluster": 0,
	}
	for cluster, want := range wantHealth {
		m := findMetric(healthyFam, map[string]string{"cluster": cluster})
		if m == nil {
			t.Errorf("missing wren_fleet_cluster_healthy{cluster=%q}", cluster)
			continue
		}
		if got := m.GetGauge().GetValue(); got != want {
			t.Errorf("wren_fleet_cluster_healthy{cluster=%q}: expected %v, got %v", cluster, want, got)
		}
	}

	durFam := fams["wren_fleet_cluster_check_duration_seconds"]
	if durFam == nil || durFam.GetType() != dto.MetricType_HISTOGRAM {
		t.Fatalf("expected HISTOGRAM metric family wren_fleet_cluster_check_duration_seconds, got %v", durFam)
	}
	for _, cluster := range []string{"ok-cluster", "bad-cluster", "timeout-cluster"} {
		m := findMetric(durFam, map[string]string{"cluster": cluster})
		if m == nil {
			t.Errorf("missing wren_fleet_cluster_check_duration_seconds{cluster=%q}", cluster)
			continue
		}
		if m.GetHistogram().GetSampleCount() < 1 || len(m.GetHistogram().GetBucket()) == 0 {
			t.Errorf("cluster %q: expected histogram sample count >= 1 and buckets > 0, got count=%d buckets=%d",
				cluster, m.GetHistogram().GetSampleCount(), len(m.GetHistogram().GetBucket()))
		}
	}

	checksFam := fams["wren_fleet_checks_total"]
	if checksFam == nil || checksFam.GetType() != dto.MetricType_COUNTER {
		t.Fatalf("expected COUNTER metric family wren_fleet_checks_total, got %v", checksFam)
	}
	wantResults := map[string]string{
		"ok-cluster":      "healthy",
		"bad-cluster":     "unhealthy",
		"timeout-cluster": "timeout",
	}
	for cluster, result := range wantResults {
		m := findMetric(checksFam, map[string]string{"cluster": cluster, "result": result})
		if m == nil {
			t.Errorf("missing wren_fleet_checks_total{cluster=%q,result=%q}", cluster, result)
			continue
		}
		if got := m.GetCounter().GetValue(); got != 1 {
			t.Errorf("wren_fleet_checks_total{cluster=%q,result=%q}: expected 1, got %v", cluster, result, got)
		}
	}
}

func Test08_ServeModeNoGoroutineLeaks(t *testing.T) {
	bin := ensureBuiltBinary(t)
	pki := newTestPKI(t)

	ok1 := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))
	ok2 := startMockK8sServer(t, pki, healthyMockHandler("v1.36.8", 0))
	hung := startBlackholeServer(t)

	kc := writeTestKubeconfig(t, filepath.Join(t.TempDir(), "kubeconfig"), pki.caPEM, []kcEntry{
		{name: "srv-ok-1", server: ok1.URL},
		{name: "srv-ok-2", server: ok2.URL},
		{name: "srv-hung", server: hung.url},
	})

	addr := fmt.Sprintf("127.0.0.1:%d", pickFreePort(t))
	cmd := exec.Command(bin,
		"--kubeconfig", kc,
		"--serve", addr,
		"--interval", "200ms",
		"--timeout", "300ms",
		"--concurrency", "3",
	)
	cmd.Env = baseChildEnv(nil)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		t.Fatalf("start binary in --serve mode: %v", err)
	}

	waitDone := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(waitDone)
	}()
	t.Cleanup(func() {
		select {
		case <-waitDone:
		default:
			_ = cmd.Process.Kill()
			<-waitDone
		}
	})

	client := &http.Client{Timeout: 2 * time.Second}
	t.Cleanup(client.CloseIdleConnections)

	// Wait for /healthz to become ready.
	readyDeadline := time.Now().Add(5 * time.Second)
	ready := false
	for time.Now().Before(readyDeadline) {
		select {
		case <-waitDone:
			t.Fatalf("--serve exited before becoming ready: err=%v\nstdout:\n%s\nstderr:\n%s", waitErr, stdout.String(), stderr.String())
		default:
		}
		resp, err := client.Get("http://" + addr + "/healthz")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("server on %s did not return HTTP 200 on /healthz within 5s\nstderr:\n%s", addr, stderr.String())
	}

	scrape := func() (map[string]*dto.MetricFamily, float64, float64) {
		resp, err := client.Get("http://" + addr + "/metrics")
		if err != nil {
			t.Fatalf("GET /metrics failed: %v", err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatalf("read /metrics body: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /metrics returned status %d", resp.StatusCode)
		}
		fams := parsePromText(t, string(body))
		goroutinesFam := fams["go_goroutines"]
		if goroutinesFam == nil || len(goroutinesFam.GetMetric()) == 0 {
			t.Fatalf("expected go_goroutines metric on /metrics")
		}
		goroutines := goroutinesFam.GetMetric()[0].GetGauge().GetValue()
		var hungTimeouts float64
		if m := findMetric(fams["wren_fleet_checks_total"], map[string]string{"cluster": "srv-hung", "result": "timeout"}); m != nil {
			hungTimeouts = m.GetCounter().GetValue()
		}
		return fams, goroutines, hungTimeouts
	}

	// Wait until at least 2 timeout cycles complete, then establish warmed-up baseline goroutine count.
	cycleDeadline := time.Now().Add(15 * time.Second)
	for {
		_, _, timeouts := scrape()
		if timeouts >= 2 {
			break
		}
		if time.Now().After(cycleDeadline) {
			t.Fatalf("expected srv-hung timeout counter to reach >= 2 within 15s, got %v", timeouts)
		}
		time.Sleep(100 * time.Millisecond)
	}

	var baselineMax float64
	for i := 0; i < 3; i++ {
		_, g, _ := scrape()
		if g > baselineMax {
			baselineMax = g
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Wait for at least 6 additional timeout cycles (total >= 8) to expose any goroutine leaks.
	var lastFams map[string]*dto.MetricFamily
	var finalTimeouts float64
	for {
		fams, _, timeouts := scrape()
		lastFams = fams
		finalTimeouts = timeouts
		if timeouts >= 8 {
			break
		}
		if time.Now().After(cycleDeadline) {
			t.Fatalf("expected srv-hung timeout counter to reach >= 8 within 15s, got %v", timeouts)
		}
		time.Sleep(100 * time.Millisecond)
	}

	finalMin := 1e9
	for i := 0; i < 3; i++ {
		fams, g, _ := scrape()
		lastFams = fams
		if g < finalMin {
			finalMin = g
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Verify fleet health gauges reflect current state.
	healthyFam := lastFams["wren_fleet_cluster_healthy"]
	for cluster, want := range map[string]float64{"srv-ok-1": 1, "srv-ok-2": 1, "srv-hung": 0} {
		m := findMetric(healthyFam, map[string]string{"cluster": cluster})
		if m == nil || m.GetGauge().GetValue() != want {
			t.Errorf("wren_fleet_cluster_healthy{cluster=%q}: expected %v, got %v", cluster, want, m)
		}
	}

	if finalMin > baselineMax+5 {
		t.Errorf("possible goroutine leak under repeated timeouts: warmed-up baseline max=%.0f, after %.0f timeout cycles min=%.0f (allowed <= %.0f)",
			baselineMax, finalTimeouts, finalMin, baselineMax+5)
	}

	// Send SIGINT and verify clean shutdown with exit code 0 within 2s.
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatalf("send SIGINT to server: %v", err)
	}
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-waitDone
		t.Fatal("--serve process did not shut down within 2s after SIGINT")
	}

	if strings.Contains(stderr.String(), "WARNING: DATA RACE") {
		t.Fatalf("data race detected in --serve mode:\n%s", stderr.String())
	}
	if waitErr != nil {
		t.Errorf("expected exit code 0 on graceful SIGINT shutdown in --serve mode, got error: %v\nstderr:\n%s", waitErr, stderr.String())
	}
}
