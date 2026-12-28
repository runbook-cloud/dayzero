# Lab 13 Notes: Build a Guarded AI Incident Triage CLI with Approval Gates

## Context

- Goal: build `wren-triage`, an offline Go incident triage CLI that gathers evidence, consults a local planner endpoint, enforces a strict tool allowlist and human approval gate, resists prompt injection from untrusted logs, and records every decision in a tamper-evident hash-chained JSONL audit log.
- Threat model and trust boundaries:

## Decision

- Tool classification (`read_only` vs `mutating` vs `disallowed`) and namespace/service scope enforcement:
- Prompt-injection sanitization and hash-chained JSONL audit format:

## Options rejected

- Letting the LLM planner execute arbitrary shell commands or trusting LLM-assigned risk levels:
- Plain unchained text logs without cryptographic tamper detection:

## Failure modes

- Break It #1 (tampering with a single byte of `audit.jsonl` and verifying `--verify-audit` detects it):
- Break It #2 (prompt-injection payload proposing `delete_namespace` even when `--approve` is set):
- Predict, Try, Explain (`cnpa`, `cnpe`) observations:

## What I would change at 10x scale

- Scaling guarded AI triage across a production fleet (OPA/Rego policy bundles, signed human approvals with OIDC identity + short-lived tokens, WORM/S3 Object Lock audit log shipping, rate limits, and automated rollback hooks):
