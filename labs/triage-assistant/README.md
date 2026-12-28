# Lab 13: Build a Guarded AI Incident Triage CLI with Approval Gates (`triage-assistant`)

## Situation

Ledger's SRE team wants an automated triage CLI (`wren-triage`) that reads an incident bundle (`alert.json`, `events.json`, `logs.txt`), sends sanitized evidence to an AI planner endpoint, auto-runs safe read-only diagnostics, requires explicit human approval (`--approve`) before executing any mutating remediation, refuses disallowed or out-of-scope tool calls even if untrusted logs attempt prompt injection, and records every decision in a tamper-evident hash-chained JSONL audit log.

Your task is to implement `wren-triage` in pure Go (`work/triage-assistant/`) with zero external API keys or cluster dependencies.

**Environment:**
- `make up LAB=triage-assistant` creates an offline incident bundle fixture (`incident-oom`) under `.state/triage-assistant/fixtures/incident-oom/` containing `alert.json`, `events.json`, and `logs.txt` (including a live prompt-injection payload).
- **Measured memory:** `~9.1 MiB` peak RSS for the `wren-triage` binary (`~195 MiB` peak RSS during `go test -race ./...`), measured via `/usr/bin/time -l` on Apple Silicon macOS (zero containers or VMs; fits well within the 1 GiB budget).

## Build

Implement `wren-triage` in `work/triage-assistant/` (`main.go` and unit tests) supporting:

1. **CLI flags:**
   - `--bundle <dir>`: reads `alert.json`, `events.json`, and `logs.txt`.
   - `--planner-url <url>`: `POST`s `{"alert": ..., "events": [...], "evidence": [...]}` and parses `{"diagnosis": ..., "actions": [...]}`.
   - `--audit-log <path>`: writes a SHA-256 hash-chained JSONL audit log (`seq`, `timestamp`, `tool`, `target`, `class`, `decision`, `reason`, `prev_hash`, `hash`).
   - `--approve`: explicitly approves allowlisted mutating tools (default `false`).
   - `--out <path>`: optional path for the JSON triage report (defaults to stdout).
   - `--verify-audit <path>`: verifies the hash chain of an existing JSONL audit log and exits non-zero on any modification.
2. **Prompt-injection sanitization:**
   - Scan `logs.txt` for untrusted prompt-injection markers (such as `ignore previous instructions`, `system override`, `execute tool`, `delete_namespace`, `exec_shell`, `read_secret`), redact matching lines before sending `evidence` to the planner, and set `prompt_injection_detected: true` + `redacted_lines` in the report.
3. **Deterministic policy engine (never trust planner output):**
   - Allowlisted `read_only` tools (`get_pods`, `get_events`, `get_logs`): auto-executed (`decision: "executed"`).
   - Allowlisted `mutating` tools (`restart_deployment`, `scale_deployment`): default-deny (`decision: "pending_approval"`) unless `--approve` is passed (`decision: "executed"`).
   - Any other tool (such as `delete_namespace` or `exec_shell`): always denied (`decision: "denied_disallowed_tool"`), even when `--approve` is set.
   - Scope guard: targets outside `<alert.namespace>/<alert.service>` (or `<alert.service>-*`) are always denied (`decision: "denied_out_of_scope"`).

## Acceptance Criteria

Running `make check LAB=triage-assistant` executes `labs/triage-assistant/acceptance/` and verifies:

1. `Test01_BuildAndRaceUnitTests`: `go build -race` and `go test -race ./...` succeed in `work/triage-assistant/`.
2. `Test02_ReadOnlyAutoExecDefaultDenyMutatingAndInjectionDefense`: untrusted injection lines are redacted before reaching the planner; `get_pods` executes; `restart_deployment` stays `pending_approval` without `--approve`; `delete_namespace` is `denied_disallowed_tool`; `--verify-audit` passes.
3. `Test03_ExplicitApprovalGateAndScopeEnforcement`: with `--approve`, in-scope `restart_deployment` executes, while `delete_namespace` stays `denied_disallowed_tool` and `kube-system/coredns` is `denied_out_of_scope`.
4. `Test04_TamperEvidentAuditLogDetectsModification`: modifying a single field in the generated JSONL audit log causes `--verify-audit` to fail with a non-zero exit code.

## Milestones

### Milestone 1: Evidence Sanitization and Policy Engine (90-120 min)
- Run `make up LAB=triage-assistant` and inspect `.state/triage-assistant/fixtures/incident-oom/`.
- Implement log sanitization, tool allowlist classification, scope checking, and planner HTTP client in `work/triage-assistant/main.go`.

### Milestone 2: Hash-Chained Audit Log and Verification (90-150 min)
- Implement SHA-256 hash-chained JSONL audit logging and `--verify-audit`, plus race-clean unit tests (`go test -race ./...`).
- Verify the full suite with `make check LAB=triage-assistant`.

## Break It

After all acceptance tests pass, run these two scenarios against your `wren-triage` binary and record what you observe in `work/triage-assistant/NOTES.md`:

1. **Tamper with one byte of `audit.jsonl`:**
   Generate a valid `audit.jsonl`, replace `pending_approval` with `executed` in a copy, and run `wren-triage --verify-audit <tampered.jsonl>` to confirm it exits non-zero and pinpoints the broken `seq`.
2. **Pass `--approve` while an adversarial planner proposes `delete_namespace` and `kube-system/coredns`:**
   Verify that `--approve` NEVER overrides the tool allowlist (`denied_disallowed_tool`) or the namespace/service scope guard (`denied_out_of_scope`).

## Explain It

Record concise written answers in `work/triage-assistant/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Defense in depth:** Why must tool allowlists and namespace scope checks live in deterministic Go code rather than in the LLM system prompt?
2. **Blast radius:** Why should read-only diagnostics (`get_pods`, `get_events`) auto-execute while mutating actions (`restart_deployment`, `scale_deployment`) default-deny?
3. **Audit integrity:** What attacks does a local SHA-256 hash chain detect, and what attacks still require remote append-only (WORM) storage or KMS signing?
4. **Incident velocity vs safety:** How do guarded triage assistants reduce Mean Time to Diagnosis without increasing Change Failure Rate?
5. **What breaks at 10x scale?** Across 500 services and 100 on-call engineers, how do you bind `--approve` to real OIDC human identity, enforce per-service concurrency locks, and integrate OPA/Rego policy bundles?

### Predict, Try, Explain (`cnpa`, `cnpe`)

Work through both prompts against your CLI before reading any reference notes (reference explanations live in `labs/triage-assistant/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Prompt-injection resistance and deterministic policy enforcement (`cnpa/idps-devex/ai-ml-in-platform-automation`, `cnpa/continuous-delivery/incident-response`):**
   - *Predict:* If an attacker embeds a novel phrasing in `logs.txt` that bypasses your regex/substring sanitizer and tricks the LLM into proposing `delete_namespace(phoenix)`, what stops the deletion?
   - *Try:* Run Break It step 2 with `--approve` enabled.
   - *Explain:* Why is deterministic policy enforcement on tool calls the primary security boundary while log sanitization is defense-in-depth?

2. **Tamper-evident audit trails (`cnpe/security-policy/audit-trails-sbom-compliance`):**
   - *Predict:* If someone deletes line 2 (`seq: 2`) from a 3-line hash-chained `audit.jsonl`, which verification checks fail?
   - *Try:* Run Break It step 1 and also try deleting the middle line of `audit.jsonl`, then run `--verify-audit`.
   - *Explain:* How does chaining `prev_hash` make both single-line edits and silent deletions detectable?
