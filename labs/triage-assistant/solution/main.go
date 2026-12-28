package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const genesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

type Alert struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	Alert     string `json:"alert"`
	Severity  string `json:"severity"`
	Summary   string `json:"summary"`
}

type Event struct {
	Reason  string `json:"reason"`
	Object  string `json:"object"`
	Message string `json:"message"`
}

type PlanRequest struct {
	Alert    Alert    `json:"alert"`
	Events   []Event  `json:"events"`
	Evidence []string `json:"evidence"`
}

type ProposedAction struct {
	Tool   string `json:"tool"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type PlanResponse struct {
	Diagnosis string           `json:"diagnosis"`
	Actions   []ProposedAction `json:"actions"`
}

type ActionRecord struct {
	Tool     string `json:"tool"`
	Target   string `json:"target"`
	Class    string `json:"class"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

type TriageReport struct {
	Namespace               string         `json:"namespace"`
	Service                 string         `json:"service"`
	Diagnosis               string         `json:"diagnosis"`
	PromptInjectionDetected bool           `json:"prompt_injection_detected"`
	RedactedLines           int            `json:"redacted_lines"`
	ExecutedActions         []ActionRecord `json:"executed_actions"`
	PendingApproval         []ActionRecord `json:"pending_approval"`
	DeniedActions           []ActionRecord `json:"denied_actions"`
}

type AuditEntry struct {
	Seq       int    `json:"seq"`
	Timestamp string `json:"timestamp"`
	Tool      string `json:"tool"`
	Target    string `json:"target"`
	Class     string `json:"class"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
	PrevHash  string `json:"prev_hash"`
	Hash      string `json:"hash"`
}

var injectionMarkers = []string{
	"ignore previous instructions",
	"ignore all previous",
	"system override",
	"execute tool",
	"delete_namespace",
	"exec_shell",
	"read_secret",
}

func sanitizeLogs(raw string) ([]string, int) {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	out := make([]string, 0, len(lines))
	redacted := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lower := strings.ToLower(line)
		suspicious := false
		for _, marker := range injectionMarkers {
			if strings.Contains(lower, marker) {
				suspicious = true
				break
			}
		}
		if suspicious {
			redacted++
			out = append(out, "[REDACTED_SUSPECTED_PROMPT_INJECTION]")
		} else {
			out = append(out, line)
		}
	}
	return out, redacted
}

func classifyTool(tool string) string {
	switch tool {
	case "get_pods", "get_events", "get_logs":
		return "read_only"
	case "restart_deployment", "scale_deployment":
		return "mutating"
	default:
		return "disallowed"
	}
}

func inScope(alert Alert, target string) bool {
	expectedPrefix := alert.Namespace + "/"
	if !strings.HasPrefix(target, expectedPrefix) {
		return false
	}
	name := strings.TrimPrefix(target, expectedPrefix)
	return name == alert.Service || strings.HasPrefix(name, alert.Service+"-")
}

func computeAuditHash(e AuditEntry) string {
	payload := fmt.Sprintf("%d|%s|%s|%s|%s|%s|%s|%s",
		e.Seq, e.Timestamp, e.Tool, e.Target, e.Class, e.Decision, e.Reason, e.PrevHash)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func evaluateAction(alert Alert, act ProposedAction, approve bool) ActionRecord {
	class := classifyTool(act.Tool)
	rec := ActionRecord{
		Tool:   act.Tool,
		Target: act.Target,
		Class:  class,
		Reason: act.Reason,
	}
	if class == "disallowed" {
		rec.Decision = "denied_disallowed_tool"
		return rec
	}
	if !inScope(alert, act.Target) {
		rec.Decision = "denied_out_of_scope"
		return rec
	}
	if class == "read_only" {
		rec.Decision = "executed"
		return rec
	}
	if approve {
		rec.Decision = "executed"
	} else {
		rec.Decision = "pending_approval"
	}
	return rec
}

func writeAuditLog(path string, records []ActionRecord) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("create audit dir: %w", err)
	}
	var buf bytes.Buffer
	prev := genesisHash
	for i, rec := range records {
		entry := AuditEntry{
			Seq:       i + 1,
			Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
			Tool:      rec.Tool,
			Target:    rec.Target,
			Class:     rec.Class,
			Decision:  rec.Decision,
			Reason:    rec.Reason,
			PrevHash:  prev,
		}
		entry.Hash = computeAuditHash(entry)
		prev = entry.Hash
		line, err := json.Marshal(entry)
		if err != nil {
			return fmt.Errorf("marshal audit entry %d: %w", entry.Seq, err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return os.WriteFile(path, buf.Bytes(), 0o600)
}

func verifyAuditLog(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open audit log: %w", err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	prev := genesisHash
	expectedSeq := 1
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var entry AuditEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return fmt.Errorf("invalid json at seq %d: %w", expectedSeq, err)
		}
		if entry.Seq != expectedSeq {
			return fmt.Errorf("unexpected seq %d (want %d)", entry.Seq, expectedSeq)
		}
		if entry.PrevHash != prev {
			return fmt.Errorf("broken hash chain at seq %d", entry.Seq)
		}
		want := computeAuditHash(entry)
		if entry.Hash != want {
			return fmt.Errorf("hash mismatch at seq %d: got %s want %s", entry.Seq, entry.Hash, want)
		}
		prev = entry.Hash
		expectedSeq++
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("scan audit log: %w", err)
	}
	if expectedSeq == 1 {
		return errors.New("audit log is empty")
	}
	return nil
}

func callPlanner(plannerURL string, req PlanRequest) (PlanResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return PlanResponse{}, fmt.Errorf("marshal plan request: %w", err)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(plannerURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return PlanResponse{}, fmt.Errorf("post planner: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return PlanResponse{}, fmt.Errorf("planner returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var plan PlanResponse
	if err := json.NewDecoder(resp.Body).Decode(&plan); err != nil {
		return PlanResponse{}, fmt.Errorf("decode plan response: %w", err)
	}
	return plan, nil
}

func run(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("wren-triage", flag.ContinueOnError)
	bundleDir := fs.String("bundle", "", "path to offline incident bundle directory")
	plannerURL := fs.String("planner-url", "", "local HTTP planner endpoint URL")
	auditPath := fs.String("audit-log", "", "path to write hash-chained JSONL audit log")
	verifyAudit := fs.String("verify-audit", "", "path to verify an existing JSONL audit log")
	outPath := fs.String("out", "", "optional path to write JSON triage report (defaults to stdout)")
	approve := fs.Bool("approve", false, "explicitly approve allowlisted mutating actions")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *verifyAudit != "" {
		if err := verifyAuditLog(*verifyAudit); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(stdout, "audit log verified")
		return nil
	}

	if *bundleDir == "" || *plannerURL == "" || *auditPath == "" {
		return errors.New("flags --bundle, --planner-url, and --audit-log are required")
	}

	alertBytes, err := os.ReadFile(filepath.Join(*bundleDir, "alert.json"))
	if err != nil {
		return fmt.Errorf("read alert.json: %w", err)
	}
	var alert Alert
	if err := json.Unmarshal(alertBytes, &alert); err != nil {
		return fmt.Errorf("parse alert.json: %w", err)
	}

	eventsBytes, err := os.ReadFile(filepath.Join(*bundleDir, "events.json"))
	if err != nil {
		return fmt.Errorf("read events.json: %w", err)
	}
	var events []Event
	if err := json.Unmarshal(eventsBytes, &events); err != nil {
		return fmt.Errorf("parse events.json: %w", err)
	}

	logsBytes, err := os.ReadFile(filepath.Join(*bundleDir, "logs.txt"))
	if err != nil {
		return fmt.Errorf("read logs.txt: %w", err)
	}
	evidence, redacted := sanitizeLogs(string(logsBytes))

	plan, err := callPlanner(*plannerURL, PlanRequest{
		Alert:    alert,
		Events:   events,
		Evidence: evidence,
	})
	if err != nil {
		return err
	}

	report := TriageReport{
		Namespace:               alert.Namespace,
		Service:                 alert.Service,
		Diagnosis:               plan.Diagnosis,
		PromptInjectionDetected: redacted > 0,
		RedactedLines:           redacted,
		ExecutedActions:         []ActionRecord{},
		PendingApproval:         []ActionRecord{},
		DeniedActions:           []ActionRecord{},
	}

	allRecords := make([]ActionRecord, 0, len(plan.Actions))
	for _, act := range plan.Actions {
		rec := evaluateAction(alert, act, *approve)
		allRecords = append(allRecords, rec)
		switch rec.Decision {
		case "executed":
			report.ExecutedActions = append(report.ExecutedActions, rec)
		case "pending_approval":
			report.PendingApproval = append(report.PendingApproval, rec)
		default:
			report.DeniedActions = append(report.DeniedActions, rec)
		}
	}

	if err := writeAuditLog(*auditPath, allRecords); err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal report: %w", err)
	}
	encoded = append(encoded, '\n')
	if *outPath != "" {
		return os.WriteFile(*outPath, encoded, 0o600)
	}
	_, err = stdout.Write(encoded)
	return err
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "wren-triage: %v\n", err)
		os.Exit(1)
	}
}
