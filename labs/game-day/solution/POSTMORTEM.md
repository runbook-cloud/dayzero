# Incident Postmortem: phoenix-payments Checkout Outage

## Summary

During the game-day exercise, `phoenix-payments` returned HTTP 503 on `/checkout` for 100% of requests, and a single pod termination caused complete service unavailability. Root cause analysis identified a mismatched `Service/phoenix-ledger` selector, an incorrect `LEDGER_URL` in `ConfigMap/phoenix-payments-config`, and missing redundancy, health probes, and PodDisruptionBudgets on both services. Remediation restored 200 OK checkout traffic and passed live Chaos Mesh `PodChaos` (`pod-kill`) fault injection with zero outage.

## Timeline

- T+00m: Synthetic probes against `http://phoenix-payments.phoenix.svc.cluster.local:8080/checkout` failed with HTTP 503 (`ledger error: Name does not resolve`).
- T+03m: Inspected `ConfigMap/phoenix-payments-config` and discovered `LEDGER_URL` pointed to `phoenix-ledger-wrong` instead of `phoenix-ledger`.
- T+05m: Inspected `kubectl -n phoenix get endpoints phoenix-ledger` and discovered zero ready endpoints due to `Service/phoenix-ledger` selecting `app: phoenix-ledger-v1` instead of `app: phoenix-ledger`.
- T+08m: Applied remediated Service selector, ConfigMap URL, multi-replica Deployments (`phoenix-payments` = 3, `phoenix-ledger` = 2), readiness/liveness probes, and PodDisruptionBudgets.
- T+12m: Verified `/checkout` returned 200 OK continuously during a live Chaos Mesh `PodChaos` (`pod-kill`, `mode: one`) experiment against `phoenix-payments`.

## Root Causes

1. `Service/phoenix-ledger` selector (`app: phoenix-ledger-v1`) did not match pod labels (`app: phoenix-ledger`), leaving the Service with zero endpoints.
2. `ConfigMap/phoenix-payments-config` set `LEDGER_URL` to `http://phoenix-ledger-wrong:8080/ledger`, causing DNS resolution failures on every checkout call.
3. `Deployment/phoenix-payments` and `Deployment/phoenix-ledger` ran with `replicas: 1`, no `readinessProbe` or `livenessProbe`, and no `PodDisruptionBudget`, eliminating fault tolerance during pod termination or node drains.

## Remediation

- Corrected `Service/phoenix-ledger` selector to `app: phoenix-ledger` and `ConfigMap/phoenix-payments-config` `LEDGER_URL` to `http://phoenix-ledger:8080/ledger`.
- Scaled `phoenix-payments` to 3 replicas (`maxUnavailable: 0`) and `phoenix-ledger` to 2 replicas with HTTP `readinessProbe` and `livenessProbe` on `/healthz:8080`.
- Added `PodDisruptionBudget/phoenix-payments-pdb` (`minAvailable: 2`) and `PodDisruptionBudget/phoenix-ledger-pdb` (`minAvailable: 1`).
- Validated resilience with Chaos Mesh `PodChaos` (`action: pod-kill`, `mode: one`) while probing `/checkout` continuously.

## Action Items

1. Add CI manifest validation (selector-to-template label matching and ConfigMap URL checks) to reduce Change Failure Rate (DORA CFR).
2. Enforce minimum replica counts, readiness/liveness probes, and PodDisruptionBudgets via admission policy for all `phoenix-*` production workloads.
3. Schedule automated weekly Chaos Mesh game-day runs in staging and track Mean Time to Recovery (DORA MTTR) and steady-state error budgets.
