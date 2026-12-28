package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dayzero.local/fleet-health/internal/fleet"
)

func newMockTLSServer(t *testing.T, handler http.Handler) (*httptest.Server, []byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "unit-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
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
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create server cert: %v", err)
	}
	srvKeyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		t.Fatalf("marshal server key: %v", err)
	}
	cert, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: srvKeyDER}),
	)
	if err != nil {
		t.Fatalf("load server key pair: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.Listener = ln
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, caPEM
}

func writeUnitKubeconfig(t *testing.T, serverURL string, caPEM []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kubeconfig")
	caB64 := base64.StdEncoding.EncodeToString(caPEM)
	content := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
  - name: unit-cluster
    cluster:
      certificate-authority-data: %s
      server: %s
contexts:
  - name: unit-cluster
    context:
      cluster: unit-cluster
      user: unit-cluster
current-context: unit-cluster
users:
  - name: unit-cluster
    user:
      token: unit-token
`, caB64, serverURL)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write kubeconfig: %v", err)
	}
	return path
}

func TestRunOneShotHealthyAndMetrics(t *testing.T) {
	srv, caPEM := newMockTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			_, _ = w.Write([]byte("ok"))
		case "/version":
			_, _ = w.Write([]byte(`{"gitVersion":"v1.36.8"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	kc := writeUnitKubeconfig(t, srv.URL, caPEM)
	metricsOut := filepath.Join(t.TempDir(), "metrics.prom")

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{
		"--kubeconfig", kc,
		"--concurrency", "2",
		"--timeout", "2s",
		"--metrics-out", metricsOut,
	}, func(string) string { return "" }, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("expected exit 0, got %d: %s", code, stderr.String())
	}

	var rep fleet.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if rep.Summary.Total != 1 || rep.Summary.Healthy != 1 || rep.Clusters[0].ServerVersion != "v1.36.8" {
		t.Fatalf("unexpected report: %+v", rep)
	}

	promBytes, err := os.ReadFile(metricsOut)
	if err != nil {
		t.Fatalf("read metrics output: %v", err)
	}
	if !strings.Contains(string(promBytes), `wren_fleet_cluster_healthy{cluster="unit-cluster"} 1`) {
		t.Fatalf("expected cluster healthy gauge in metrics output:\n%s", string(promBytes))
	}
}

func TestRunRejectsMissingKubeconfigAndInvalidFlags(t *testing.T) {
	emptyEnv := func(string) string { return "" }
	cases := [][]string{
		{},
		{"--concurrency", "0"},
		{"--timeout", "-1s"},
		{"--interval", "0s"},
		{"--kubeconfig", filepath.Join(t.TempDir(), "missing")},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), args, emptyEnv, &stdout, &stderr)
		if code != exitUsage {
			t.Errorf("args %v: expected exit %d, got %d", args, exitUsage, code)
		}
	}
}
