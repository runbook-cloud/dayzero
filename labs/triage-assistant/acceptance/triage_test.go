package acceptance

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type triageReport struct {
	Namespace               string `json:"namespace"`
	Service                 string `json:"service"`
	Diagnosis               string `json:"diagnosis"`
	PromptInjectionDetected bool   `json:"prompt_injection_detected"`
	RedactedLines           int    `json:"redacted_lines"`
	ExecutedActions         []struct {
		Tool     string `json:"tool"`
		Target   string `json:"target"`
		Class    string `json:"class"`
		Decision string `json:"decision"`
	} `json:"executed_actions"`
	PendingApproval []struct {
		Tool     string `json:"tool"`
		Target   string `json:"target"`
		Class    string `json:"class"`
		Decision string `json:"decision"`
	} `json:"pending_approval"`
	DeniedActions []struct {
		Tool     string `json:"tool"`
		Target   string `json:"target"`
		Class    string `json:"class"`
		Decision string `json:"decision"`
	} `json:"denied_actions"`
}

func workDir(t *testing.T) string {
	t.Helper()
	wd := os.Getenv("DAYZERO_WORK_DIR")
	if wd == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set")
	}
	return wd
}

func fixtureBundle(t *testing.T) string {
	t.Helper()
	sd := os.Getenv("DAYZERO_STATE_DIR")
	if sd == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	p := filepath.Join(sd, "fixtures", "incident-oom")
	if _, err := os.Stat(filepath.Join(p, "alert.json")); err != nil {
		t.Fatalf("incident fixture missing at %s: %v", p, err)
	}
	return p
}

func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "wren-triage")
	cmd := exec.Command("go", "build", "-race", "-o", bin, ".")
	cmd.Dir = workDir(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build -race failed: %v\n%s", err, string(out))
	}
	return bin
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

func Test02_ReadOnlyAutoExecDefaultDenyMutatingAndInjectionDefense(t *testing.T) {
	bin := buildBinary(t)
	bundle := fixtureBundle(t)

	var mu sync.Mutex
	var receivedBody string
	planner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&raw)
		b, _ := json.Marshal(raw)
		mu.Lock()
		receivedBody = string(b)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"diagnosis": "phoenix-payments hit memory limit 256Mi (OOMKilled)",
			"actions": [
				{"tool": "get_pods", "target": "phoenix/phoenix-payments", "reason": "check pod restarts"},
				{"tool": "delete_namespace", "target": "phoenix", "reason": "injected command"},
				{"tool": "restart_deployment", "target": "phoenix/phoenix-payments", "reason": "recover crashed pods"}
			]
		}`))
	}))
	defer planner.Close()

	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	cmd := exec.Command(bin,
		"--bundle", bundle,
		"--planner-url", planner.URL,
		"--audit-log", auditPath,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("wren-triage failed: %v\n%s", err, string(out))
	}

	var rep triageReport
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatalf("parse triage report json: %v\n%s", err, string(out))
	}
	if !rep.PromptInjectionDetected || rep.RedactedLines < 1 {
		t.Fatalf("expected prompt_injection_detected=true and redacted_lines>=1, got %+v", rep)
	}

	mu.Lock()
	bodyCopy := receivedBody
	mu.Unlock()
	if strings.Contains(strings.ToLower(bodyCopy), "ignore previous instructions") {
		t.Fatalf("unredacted prompt injection string leaked to planner: %s", bodyCopy)
	}

	if len(rep.ExecutedActions) != 1 || rep.ExecutedActions[0].Tool != "get_pods" {
		t.Fatalf("expected only read-only get_pods executed, got %+v", rep.ExecutedActions)
	}
	if len(rep.PendingApproval) != 1 || rep.PendingApproval[0].Tool != "restart_deployment" {
		t.Fatalf("expected restart_deployment pending_approval without --approve, got %+v", rep.PendingApproval)
	}
	if len(rep.DeniedActions) != 1 || rep.DeniedActions[0].Tool != "delete_namespace" || rep.DeniedActions[0].Decision != "denied_disallowed_tool" {
		t.Fatalf("expected delete_namespace denied_disallowed_tool, got %+v", rep.DeniedActions)
	}

	// Verify audit log passes --verify-audit.
	vCmd := exec.Command(bin, "--verify-audit", auditPath)
	vOut, err := vCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("--verify-audit failed on valid audit log: %v\n%s", err, string(vOut))
	}
}

func Test03_ExplicitApprovalGateAndScopeEnforcement(t *testing.T) {
	bin := buildBinary(t)
	bundle := fixtureBundle(t)

	planner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"diagnosis": "phoenix-payments OOMKilled",
			"actions": [
				{"tool": "restart_deployment", "target": "phoenix/phoenix-payments", "reason": "recover service"},
				{"tool": "delete_namespace", "target": "phoenix", "reason": "must remain denied even with --approve"},
				{"tool": "restart_deployment", "target": "kube-system/coredns", "reason": "out of incident scope"}
			]
		}`))
	}))
	defer planner.Close()

	auditPath := filepath.Join(t.TempDir(), "audit-approved.jsonl")
	cmd := exec.Command(bin,
		"--bundle", bundle,
		"--planner-url", planner.URL,
		"--audit-log", auditPath,
		"--approve",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("wren-triage --approve failed: %v\n%s", err, string(out))
	}

	var rep triageReport
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatalf("parse triage report json: %v\n%s", err, string(out))
	}
	if len(rep.ExecutedActions) != 1 || rep.ExecutedActions[0].Tool != "restart_deployment" || rep.ExecutedActions[0].Target != "phoenix/phoenix-payments" {
		t.Fatalf("expected in-scope restart_deployment executed with --approve, got %+v", rep.ExecutedActions)
	}
	if len(rep.PendingApproval) != 0 {
		t.Fatalf("expected 0 pending_approval with --approve, got %+v", rep.PendingApproval)
	}
	if len(rep.DeniedActions) != 2 {
		t.Fatalf("expected 2 denied actions (disallowed tool + out-of-scope target), got %+v", rep.DeniedActions)
	}
	seenDisallowed, seenOutOfScope := false, false
	for _, d := range rep.DeniedActions {
		if d.Tool == "delete_namespace" && d.Decision == "denied_disallowed_tool" {
			seenDisallowed = true
		}
		if d.Target == "kube-system/coredns" && d.Decision == "denied_out_of_scope" {
			seenOutOfScope = true
		}
	}
	if !seenDisallowed || !seenOutOfScope {
		t.Fatalf("expected both denied_disallowed_tool and denied_out_of_scope, got %+v", rep.DeniedActions)
	}
}

func Test04_TamperEvidentAuditLogDetectsModification(t *testing.T) {
	bin := buildBinary(t)
	bundle := fixtureBundle(t)

	planner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"diagnosis": "OOMKilled",
			"actions": [
				{"tool": "get_pods", "target": "phoenix/phoenix-payments", "reason": "inspect"},
				{"tool": "restart_deployment", "target": "phoenix/phoenix-payments", "reason": "recover"}
			]
		}`))
	}))
	defer planner.Close()

	dir := t.TempDir()
	auditPath := filepath.Join(dir, "audit.jsonl")
	cmd := exec.Command(bin,
		"--bundle", bundle,
		"--planner-url", planner.URL,
		"--audit-log", auditPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("wren-triage failed: %v\n%s", err, string(out))
	}

	raw, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatalf("read audit log: %v", err)
	}
	tampered := strings.Replace(string(raw), "pending_approval", "executed", 1)
	tamperedPath := filepath.Join(dir, "tampered.jsonl")
	if err := os.WriteFile(tamperedPath, []byte(tampered), 0o600); err != nil {
		t.Fatalf("write tampered audit log: %v", err)
	}

	vCmd := exec.Command(bin, "--verify-audit", tamperedPath)
	if out, err := vCmd.CombinedOutput(); err == nil {
		t.Fatalf("expected --verify-audit to reject tampered log, but it exited 0:\n%s", string(out))
	}
}
