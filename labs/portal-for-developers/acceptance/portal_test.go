package acceptance

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readPortalURL(t *testing.T) string {
	t.Helper()
	stateDir := os.Getenv("DAYZERO_STATE_DIR")
	if stateDir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	f, err := os.Open(filepath.Join(stateDir, "ports.env"))
	if err != nil {
		t.Fatalf("open ports.env: %v", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "=")
		if ok && strings.TrimSpace(k) == "PORTAL_URL" {
			return strings.TrimSpace(v)
		}
	}
	t.Fatal("PORTAL_URL missing from ports.env")
	return ""
}

func httpClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
		},
	}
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

func httpGet(url string) (int, string, error) {
	resp, err := httpClient().Get(url)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(body), nil
}

func httpPost(url, contentType, payload string) (int, string, error) {
	resp, err := httpClient().Post(url, contentType, bytes.NewBufferString(payload))
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(body), nil
}

func Test01_PortalLiveAndLayeredProductionConfig(t *testing.T) {
	baseURL := readPortalURL(t)

	waitUntil(t, 45*time.Second, 2*time.Second, "portal /healthcheck returns production title", func() (bool, string) {
		code, body, err := httpGet(baseURL + "/healthcheck")
		if err != nil {
			return false, err.Error()
		}
		if code == 200 && strings.Contains(body, "Ledger Developer Portal") {
			return true, ""
		}
		return false, fmt.Sprintf("code=%d body=%q", code, body)
	})

	code, html, err := httpGet(baseURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	if code != 200 || !strings.Contains(html, "Ledger Developer Portal") || !strings.Contains(html, "Wren Readiness Plugin") {
		t.Fatalf("GET / missing expected frontend content: code=%d body=%q", code, html)
	}
}

func Test02_SoftwareCatalogEntitiesAnnotationsAndRelations(t *testing.T) {
	baseURL := readPortalURL(t)
	code, body, err := httpGet(baseURL + "/api/catalog/entities")
	if err != nil {
		t.Fatalf("GET /api/catalog/entities: %v", err)
	}
	if code != 200 {
		t.Fatalf("GET /api/catalog/entities status=%d body=%q", code, body)
	}

	var entities []struct {
		Kind     string `json:"kind"`
		Metadata struct {
			Name        string            `json:"name"`
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
		Relations []struct {
			Type      string `json:"type"`
			TargetRef string `json:"targetRef"`
		} `json:"relations"`
	}
	if err := json.Unmarshal([]byte(body), &entities); err != nil {
		t.Fatalf("unmarshal entities: %v", err)
	}

	kinds := make(map[string]bool)
	var foundCheckout bool
	for _, e := range entities {
		kinds[e.Kind] = true
		if e.Kind == "Component" && e.Metadata.Name == "phoenix-checkout" {
			foundCheckout = true
			if e.Metadata.Annotations["backstage.io/kubernetes-id"] != "phoenix-checkout" {
				t.Fatalf("phoenix-checkout missing backstage.io/kubernetes-id annotation")
			}
			if e.Metadata.Annotations["backstage.io/techdocs-ref"] == "" {
				t.Fatalf("phoenix-checkout missing backstage.io/techdocs-ref annotation")
			}
			var hasAPI, hasDB bool
			for _, r := range e.Relations {
				if r.Type == "providesApi" && r.TargetRef == "api:default/phoenix-checkout-api" {
					hasAPI = true
				}
				if r.Type == "dependsOn" && r.TargetRef == "resource:default/phoenix-ledger-db" {
					hasDB = true
				}
			}
			if !hasAPI || !hasDB {
				t.Fatalf("phoenix-checkout missing expected relations (hasAPI=%v hasDB=%v)", hasAPI, hasDB)
			}
		}
	}

	for _, reqKind := range []string{"Domain", "System", "Component", "API", "Resource", "Group", "User", "Template"} {
		if !kinds[reqKind] {
			t.Fatalf("catalog missing required entity kind %q", reqKind)
		}
	}
	if !foundCheckout {
		t.Fatal("Component/phoenix-checkout not found in catalog")
	}
}

func Test03_CustomBackendPluginReadinessEndpoint(t *testing.T) {
	baseURL := readPortalURL(t)
	code, body, err := httpGet(baseURL + "/api/wren-readiness/summary")
	if err != nil {
		t.Fatalf("GET /api/wren-readiness/summary: %v", err)
	}
	if code != 200 {
		t.Fatalf("wren-readiness status=%d body=%q", code, body)
	}
	var summary struct {
		Plugin          string `json:"plugin"`
		TotalComponents int    `json:"totalComponents"`
		ReadyCount      int    `json:"readyCount"`
	}
	if err := json.Unmarshal([]byte(body), &summary); err != nil {
		t.Fatalf("unmarshal readiness summary: %v", err)
	}
	if summary.Plugin != "wren-readiness" || summary.TotalComponents < 1 || summary.ReadyCount != summary.TotalComponents {
		t.Fatalf("unexpected readiness summary: %+v", summary)
	}
}

func Test04_CatalogIngestionValidationRejectsMalformedEntity(t *testing.T) {
	baseURL := readPortalURL(t)
	malformed := `apiVersion: backstage.io/v1alpha1
kind: Component
metadata:
  name: broken-service
spec:
  type: service
  lifecycle: production
`
	code, body, err := httpPost(baseURL+"/api/catalog/validate-entity", "text/yaml", malformed)
	if err != nil {
		t.Fatalf("POST /api/catalog/validate-entity: %v", err)
	}
	if code != 400 || !strings.Contains(body, "spec.owner") {
		t.Fatalf("expected 400 with spec.owner error, got code=%d body=%q", code, body)
	}
}
