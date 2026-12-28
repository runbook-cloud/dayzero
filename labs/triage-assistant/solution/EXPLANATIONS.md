# Lab 13 Reference Explanations: Build a Guarded AI Incident Triage CLI with Approval Gates

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/triage-assistant/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. Prompt-injection resistance and deterministic policy enforcement (`cnpa/idps-devex/ai-ml-in-platform-automation`, `cnpa/continuous-delivery/incident-response`)

- **Why prompt sanitization alone is never enough:**
  Redacting known prompt-injection phrases from untrusted pod logs (`logs.txt`) reduces the chance of an LLM planner being hijacked, but adversaries can always invent new phrasings, encodings, or indirect injections. Treating the LLM output as untrusted input and enforcing a deterministic Go policy engine (strict tool allowlist, namespace/service scope check, and explicit `--approve` gate for mutating tools) guarantees that even a fully compromised planner can never execute `delete_namespace`, `exec_shell`, or touch `kube-system/coredns`.
- **Separation of read-only vs mutating actions:**
  Auto-executing allowlisted read-only tools (`get_pods`, `get_events`, `get_logs`) accelerates Mean Time to Diagnosis (MTTD), while default-denying mutating tools (`restart_deployment`, `scale_deployment`) until a human explicitly approves (`--approve`) keeps humans in control of blast radius.
- **Official references:**
  - OWASP Top 10 for LLM Applications (LLM01 Prompt Injection, LLM06 Excessive Agency): https://genai.owasp.org/llm-top-10/

### 2. Tamper-evident audit trails (`cnpe/security-policy/audit-trails-sbom-compliance`)

- **How hash chaining prevents silent log alteration:**
  Each JSONL audit record embeds the SHA-256 hash of the previous record (`prev_hash`) and hashes all fields (`seq|timestamp|tool|target|class|decision|reason|prev_hash`) into `hash`. Changing a single character (for example, changing `pending_approval` to `executed`, deleting a denied entry, or reordering lines) invalidates that entry's `hash` and every subsequent entry's `prev_hash`, causing `--verify-audit` to fail immediately.
- **Production hardening at 10x scale:**
  Hash chaining detects local tampering, but an attacker with write access to disk could rewrite the entire chain from `seq=1`. Production compliance systems ship each entry to append-only remote storage (WORM / S3 Object Lock) or sign periodic chain roots with an external KMS/HSM key.
