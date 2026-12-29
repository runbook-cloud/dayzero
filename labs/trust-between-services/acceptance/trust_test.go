package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func kubeconfigPath(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func stateDirPath(t *testing.T) string {
	t.Helper()
	sd := os.Getenv("DAYZERO_STATE_DIR")
	if sd == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	return sd
}

func readToken(t *testing.T, filename string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(stateDirPath(t), filename))
	if err != nil {
		t.Fatalf("read %s: %v", filename, err)
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		t.Fatalf("%s is empty", filename)
	}
	return tok
}

func kubectl(t *testing.T, args ...string) (string, error) {
	t.Helper()
	full := append([]string{"--kubeconfig", kubeconfigPath(t)}, args...)
	cmd := exec.Command("kubectl", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("kubectl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func waitUntil(t *testing.T, timeout, interval time.Duration, desc string, fn func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastMsg string
	for time.Now().Before(deadline) {
		ok, msg := fn()
		if ok {
			return
		}
		lastMsg = msg
		time.Sleep(interval)
	}
	t.Fatalf("timed out waiting for %s (last state: %s)", desc, lastMsg)
}

const probePy = `
import sys, urllib.request, urllib.error
method, url, token = sys.argv[1], sys.argv[2], sys.argv[3]
headers = {}
if token:
    headers["Authorization"] = "Bearer " + token
req = urllib.request.Request(url, method=method, headers=headers)
try:
    with urllib.request.urlopen(req, timeout=5) as resp:
        print(f"STATUS:{resp.status}")
except urllib.error.HTTPError as e:
    print(f"STATUS:{e.code}")
except Exception as e:
    print(f"ERR:{type(e).__name__}:{e}")
`

func httpProbe(t *testing.T, ns, deploy, container, method, url, token string) (status int, errText string, err error) {
	t.Helper()
	out, err := kubectl(t,
		"-n", ns, "exec", "-c", container, "deployment/"+deploy, "--",
		"python3", "-c", probePy, method, url, token,
	)
	if err != nil {
		return 0, "", err
	}
	if strings.HasPrefix(out, "STATUS:") {
		code, convErr := strconv.Atoi(strings.TrimPrefix(out, "STATUS:"))
		if convErr != nil {
			return 0, "", fmt.Errorf("parse status %q: %w", out, convErr)
		}
		return code, "", nil
	}
	if strings.HasPrefix(out, "ERR:") {
		return 0, strings.TrimPrefix(out, "ERR:"), nil
	}
	return 0, "", fmt.Errorf("unexpected probe output: %q", out)
}

func Test01_MeshAndSidecarsInjected(t *testing.T) {
	raw, err := kubectl(t, "-n", "istio-system", "get", "deployment", "istiod", "-o", "jsonpath={.status.readyReplicas}")
	if err != nil || raw == "" || raw == "0" {
		t.Fatalf("istiod not ready: readyReplicas=%q err=%v", raw, err)
	}

	injLabel, err := kubectl(t, "get", "namespace", "phoenix", "-o", "jsonpath={.metadata.labels.istio-injection}")
	if err != nil || injLabel != "enabled" {
		t.Fatalf("namespace phoenix missing istio-injection=enabled: got %q err=%v", injLabel, err)
	}

	for _, app := range []string{"phoenix-payments", "phoenix-api", "phoenix-viewer"} {
		podJSON, err := kubectl(t, "-n", "phoenix", "get", "pods", "-l", "app="+app, "-o", "json")
		if err != nil {
			t.Fatalf("get pods for %s: %v", app, err)
		}
		var list struct {
			Items []struct {
				Spec struct {
					Containers []struct {
						Name string `json:"name"`
					} `json:"containers"`
					InitContainers []struct {
						Name string `json:"name"`
					} `json:"initContainers"`
				} `json:"spec"`
			} `json:"items"`
		}
		if err := json.Unmarshal([]byte(podJSON), &list); err != nil {
			t.Fatalf("unmarshal pods for %s: %v", app, err)
		}
		if len(list.Items) == 0 {
			t.Fatalf("no pods found for app=%s", app)
		}
		hasProxy := false
		for _, c := range list.Items[0].Spec.Containers {
			if c.Name == "istio-proxy" {
				hasProxy = true
			}
		}
		for _, c := range list.Items[0].Spec.InitContainers {
			if c.Name == "istio-proxy" {
				hasProxy = true
			}
		}
		if !hasProxy {
			t.Fatalf("pod for %s is missing injected istio-proxy sidecar", app)
		}
	}
}

func Test02_StrictMTLSRejectsPlaintextAndAllowsMesh(t *testing.T) {
	mode, err := kubectl(t, "-n", "phoenix", "get", "peerauthentication", "default", "-o", "jsonpath={.spec.mtls.mode}")
	if err != nil || mode != "STRICT" {
		t.Fatalf("PeerAuthentication/default mtls.mode=%q (want STRICT), err=%v", mode, err)
	}

	tlsMode, err := kubectl(t, "-n", "phoenix", "get", "destinationrule", "phoenix-payments", "-o", "jsonpath={.spec.trafficPolicy.tls.mode}")
	if err != nil || tlsMode != "ISTIO_MUTUAL" {
		t.Fatalf("DestinationRule/phoenix-payments tls.mode=%q (want ISTIO_MUTUAL), err=%v", tlsMode, err)
	}

	const healthURL = "http://phoenix-payments.phoenix.svc.cluster.local:8080/healthz"

	waitUntil(t, 60*time.Second, 2*time.Second, "unmeshed plaintext request rejected by STRICT mTLS", func() (bool, string) {
		code, errText, err := httpProbe(t, "unmeshed", "unmeshed-probe", "probe", "GET", healthURL, "")
		if err != nil {
			return false, err.Error()
		}
		if code == 200 {
			return false, "plaintext request unexpectedly returned HTTP 200"
		}
		if errText != "" || code >= 400 {
			return true, ""
		}
		return false, fmt.Sprintf("code=%d err=%q", code, errText)
	})

	waitUntil(t, 60*time.Second, 2*time.Second, "meshed phoenix-api GET /healthz succeeds over mTLS", func() (bool, string) {
		code, errText, err := httpProbe(t, "phoenix", "phoenix-api", "api", "GET", healthURL, "")
		if err != nil {
			return false, err.Error()
		}
		if code == 200 {
			return true, ""
		}
		return false, fmt.Sprintf("code=%d err=%q", code, errText)
	})
}

func Test03_JWTAndL7AuthorizationEnforced(t *testing.T) {
	validJWT := readToken(t, "valid.jwt")
	invalidJWT := readToken(t, "invalid.jwt")
	const chargesURL = "http://phoenix-payments.phoenix.svc.cluster.local:8080/charges"

	cases := []struct {
		name      string
		deploy    string
		container string
		method    string
		token     string
		wantCode  int
	}{
		{
			name:      "phoenix-api without JWT rejected 403",
			deploy:    "phoenix-api",
			container: "api",
			method:    "GET",
			token:     "",
			wantCode:  403,
		},
		{
			name:      "phoenix-api with invalid JWT rejected 401",
			deploy:    "phoenix-api",
			container: "api",
			method:    "GET",
			token:     invalidJWT,
			wantCode:  401,
		},
		{
			name:      "phoenix-viewer with valid JWT rejected 403",
			deploy:    "phoenix-viewer",
			container: "viewer",
			method:    "GET",
			token:     validJWT,
			wantCode:  403,
		},
		{
			name:      "phoenix-api DELETE /charges with valid JWT rejected 403",
			deploy:    "phoenix-api",
			container: "api",
			method:    "DELETE",
			token:     validJWT,
			wantCode:  403,
		},
		{
			name:      "phoenix-api GET /charges with valid JWT allowed 200",
			deploy:    "phoenix-api",
			container: "api",
			method:    "GET",
			token:     validJWT,
			wantCode:  200,
		},
		{
			name:      "phoenix-api POST /charges with valid JWT allowed 200",
			deploy:    "phoenix-api",
			container: "api",
			method:    "POST",
			token:     validJWT,
			wantCode:  200,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			waitUntil(t, 60*time.Second, 2*time.Second, tc.name, func() (bool, string) {
				code, errText, err := httpProbe(t, "phoenix", tc.deploy, tc.container, tc.method, chargesURL, tc.token)
				if err != nil {
					return false, err.Error()
				}
				if code == tc.wantCode {
					return true, ""
				}
				return false, fmt.Sprintf("got code=%d err=%q want=%d", code, errText, tc.wantCode)
			})
		})
	}
}
