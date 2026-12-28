# Lab 12 Reference Explanations: Inject Faults with Chaos Mesh and Run Live Incident Remediation

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/game-day/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. Incident diagnosis, remediation, and DORA metrics (`cnpa/continuous-delivery/incident-response`, `cnpa/measuring/dora-metrics`, `cnpe/observability-ops/incident-diagnosis-remediation`)

- **Systematic triage order (symptom -> dependency -> endpoints -> config):**
  Probing `/checkout` immediately returned `503` with `Name does not resolve`, pointing straight to `ConfigMap/phoenix-payments-config` (`LEDGER_URL`). Fixing `LEDGER_URL` alone still fails with `Connection refused` because `Service/phoenix-ledger` had zero endpoints (`selector: app=phoenix-ledger-v1` vs pod label `app=phoenix-ledger`). Checking `get endpoints` / `get endpointslices` right after checking DNS/ConfigMap catches selector drift in seconds.
- **DORA metrics connection (MTTR and Change Failure Rate):**
  - *Mean Time to Recovery (MTTR)* drops when services expose structured error messages, clear health endpoints (`/healthz`), and declarative GitOps/manifest remediation that rolls out cleanly.
  - *Change Failure Rate (CFR)* drops when CI validates Service selectors against Deployment pod template labels and tests changes in staging before production.
- **Official references:**
  - Kubernetes Service Debugging: https://kubernetes.io/docs/tasks/debug/debug-application/debug-service/
  - DORA Metrics: https://dora.dev/guides/dora-metrics-four-keys/

### 2. Fault injection and resilience features (`ica/traffic-management/fault-injection`, `ica/traffic-management/resilience-features`, `cnpe/architecture-infra/cost-rightsizing-scaling`)

- **Why `PodChaos` (`pod-kill`) succeeds without downtime once hardened:**
  With `replicas: 3`, HTTP `readinessProbe` on `/healthz`, and `PodDisruptionBudget` (`minAvailable: 2`), killing one `phoenix-payments` pod leaves two healthy pods in `EndpointSlice` immediately while the ReplicaSet schedules a replacement. Because the replacement pod does not receive traffic until its `readinessProbe` succeeds, callers see zero failed requests during recovery.
- **Why `NetworkChaos` latency exposes missing timeouts and retries:**
  Injecting `2s` of network delay between `phoenix-payments` and `phoenix-ledger` exceeds `phoenix-payments`'s `1.5s` client timeout, turning a slow dependency into `503` responses (fail-fast instead of thread exhaustion). Pairing tight timeouts with bounded retries, jitter, and circuit breaking (such as Istio `VirtualService` timeouts/retries and `DestinationRule` outlier detection) prevents cascading failures.
- **Official references:**
  - Chaos Mesh PodChaos: https://chaos-mesh.org/docs/simulate-pod-chaos-on-kubernetes/
  - Chaos Mesh NetworkChaos: https://chaos-mesh.org/docs/simulate-network-chaos-on-kubernetes/
  - Kubernetes PodDisruptionBudget: https://kubernetes.io/docs/tasks/run-application/configure-pdb/
