# Lab 12 Notes: Inject Faults with Chaos Mesh and Run Live Incident Remediation

## Context

- Goal: triage and remediate a live degraded `phoenix-payments` / `phoenix-ledger` incident, harden both services against Chaos Mesh fault injection, and write a structured postmortem.
- Initial symptoms observed in `phoenix`:

## Decision

- Remediation applied to restore `phoenix-payments` -> `phoenix-ledger` connectivity:
- Resilience hardening chosen (replicas, readiness/liveness probes, PodDisruptionBudgets, Chaos Mesh `PodChaos` experiment):

## Options rejected

- Scaling replicas without readiness probes or PodDisruptionBudgets:
- Relying on manual pod restarts instead of automated Chaos Mesh game-day validation:

## Failure modes

- Break It #1 (Chaos Mesh `PodChaos` `pod-kill` against `phoenix-payments` and observing live traffic continuity):
- Break It #2 (Chaos Mesh `NetworkChaos` latency injection between `phoenix-payments` and `phoenix-ledger` and observing timeout behavior):
- Predict, Try, Explain (`cnpa`, `ica`, `cnpe`) observations:

## What I would change at 10x scale

- Scaling chaos engineering and incident response across 50 microservices (automated steady-state hypothesis checks, blast-radius guards, error-budget gates, DORA MTTR/CFR tracking, and blameless postmortem action-item SLAs):
