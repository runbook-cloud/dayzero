# Lab 6 Notes: Fleet Rollout (`wren-rollout`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/fleet-rollout/README.md`.

## Context

- Why does Ledger roll out `phoenix-*` releases across `ledger-staging`, `ledger-us-east`, and `ledger-eu-west` in sequential waves instead of updating every cluster simultaneously?
- What health signals gate progression from one wave to the next?

## Decision

- How did you structure pre-flight validation, per-cluster state snapshots, sequential wave execution, health-gate polling, and automatic rollback?
- How did you ensure re-running an already-converged plan is idempotent?

## Options rejected

- What alternative designs did you consider (for example rolling out all clusters in parallel, skipping pre-rollout snapshots, relying on `kubectl rollout undo`, or continuing to Wave 2 after Wave 1 fails) and why did you reject them?

## Failure modes

- What happens when a bad image is pushed to Wave 0 (`ledger-staging`)?
- What happens when Wave 0 succeeds and Wave 1 hits an unreachable cluster or CrashLoopBackOff?
- What happens if `wren-rollout` itself crashes mid-wave between applying Wave 0 and starting Wave 1?

## What I would change at 10x scale

- What breaks when Ledger scales from 3 clusters to 500 clusters (CLI-driven push state vs GitOps pull reconcilers like Argo CD ApplicationSets / Flux, persistent rollout state store, bake times, automated SLO burn-rate gates, partial-wave failure budgets)?
- How does wave-based fleet rollout interact with GitOps continuous reconciliation (preventing auto-sync from fighting an imperative rollback)?
