# Lab 12: Inject Faults with Chaos Mesh and Run Live Incident Remediation (`game-day`)

## Situation

Ledger's `phoenix-payments` checkout service is paging on-call: synthetic probes to `/checkout` are returning HTTP `503` in namespace `phoenix`, and the platform team has a Chaos Mesh game day scheduled to verify that `phoenix-payments` survives live pod termination with zero outage.

Your task is to triage the live broken stack in namespace `phoenix`, remediate the hidden configuration and Service-routing faults, harden both `phoenix-payments` and `phoenix-ledger` with multi-replica redundancy, health probes, and `PodDisruptionBudget`s, verify survival under a live Chaos Mesh `PodChaos` (`pod-kill`) experiment, and write a structured blameless incident postmortem.

**Environment:**
- `make up LAB=game-day` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running Chaos Mesh `v2.8.10` (`chaos-controller-manager` + `chaos-daemon` on `containerd`), a deliberately degraded `phoenix` stack (`phoenix-payments`, `phoenix-ledger`, and `wren-probe`), with all images pinned to verified multi-arch digests and `~/.kube/config` untouched.
- **Measured memory:** `~1.04 GiB` peak (`882.7 MiB` baseline after provisioning, `1.042 GiB` after remediation and live Chaos Mesh `PodChaos` tests), measured via `docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'` on the `kind` control-plane container on Apple Silicon macOS with Colima (fits comfortably within the 4 GiB budget).

## Build

Diagnose the live failures in namespace `phoenix`, author your remediation manifests in `work/game-day/manifests/remediation.yaml`, apply them with `work/game-day/apply.sh`, and complete `work/game-day/POSTMORTEM.md`:

1. **Diagnose and fix the broken `phoenix` stack:**
   - Probe `http://phoenix-payments.phoenix.svc.cluster.local:8080/checkout` from `deploy/wren-probe` and inspect `ConfigMap/phoenix-payments-config`, `Service/phoenix-ledger`, and `EndpointSlice`s in namespace `phoenix`.
   - Fix `ConfigMap/phoenix-payments-config` so `LEDGER_URL` points to `http://phoenix-ledger:8080/ledger`.
   - Fix `Service/phoenix-ledger` selector so it matches the `phoenix-ledger` pods (`app: phoenix-ledger`).
2. **Harden for fault tolerance:**
   - Scale `Deployment/phoenix-ledger` to `replicas: 2` and `Deployment/phoenix-payments` to `replicas: 3` (`maxUnavailable: 0`).
   - Add HTTP `readinessProbe` and `livenessProbe` (`/healthz` on port `8080`) to both Deployments.
   - Create `PodDisruptionBudget/phoenix-payments-pdb` (`minAvailable: 2`) and `PodDisruptionBudget/phoenix-ledger-pdb` (`minAvailable: 1`).
3. **Document the incident (`work/game-day/POSTMORTEM.md`):**
   - Complete all five required sections (`## Summary`, `## Timeline`, `## Root Causes`, `## Remediation`, `## Action Items`) with concrete findings and DORA MTTR / Change Failure Rate follow-ups.

## Acceptance Criteria

Running `make check LAB=game-day` executes `labs/game-day/acceptance/` and verifies:

1. `Test01_ChaosMeshReadyAndFaultsRemediated`: Chaos Mesh `chaos-controller-manager` and `chaos-daemon` are Ready; `Service/phoenix-ledger` has `>= 2` ready endpoints; `Deployment/phoenix-payments` has `>= 3` ready replicas with both `readinessProbe` and `livenessProbe`; `phoenix-payments-pdb` (`minAvailable >= 2`) and `phoenix-ledger-pdb` (`minAvailable >= 1`) exist; 5/5 `/checkout` probes return HTTP `200 OK`.
2. `Test02_SurvivesChaosMeshPodKill`: a live Chaos Mesh `PodChaos` (`action: pod-kill`, `mode: one`) kills a `phoenix-payments` pod while 20 `/checkout` probes run continuously (`>= 18/20` succeed with HTTP `200 OK`), and the Deployment self-heals back to 3 Ready replicas with a new pod UID.
3. `Test03_PostmortemDocumentComplete`: `POSTMORTEM.md` exists in the workspace with all five required sections completed and no `TODO` placeholders.

## Milestones

### Milestone 1: Live Incident Triage and Remediation (90-120 min)
- Run `make up LAB=game-day`, reproduce the `503` failure from `deploy/wren-probe`, and inspect `ConfigMap`, `Service`, and `EndpointSlice` resources:
  ```bash
  kubectl --kubeconfig .state/game-day/kubeconfig -n phoenix exec deploy/wren-probe -- python3 -c 'import urllib.request; print(urllib.request.urlopen("http://phoenix-payments:8080/checkout").read().decode())'
  kubectl --kubeconfig .state/game-day/kubeconfig -n phoenix get endpointslices -l kubernetes.io/service-name=phoenix-ledger
  ```
- Author `work/game-day/manifests/remediation.yaml` and apply with `DAYZERO_KUBECONFIG=.state/game-day/kubeconfig work/game-day/apply.sh`.

### Milestone 2: Chaos Mesh Validation and Postmortem (90-150 min)
- Verify `phoenix-payments` survives a live `PodChaos` (`pod-kill`) and complete `work/game-day/POSTMORTEM.md`.
- Verify the full suite with `make check LAB=game-day`.

## Break It

After all acceptance tests pass, inject these two Chaos Mesh experiments against your cluster and record what you observe in `work/game-day/NOTES.md`:

1. **Manual `PodChaos` (`pod-kill`) during live probes:**
   Apply a `PodChaos` (`action: pod-kill`, `mode: one`) targeting `app: phoenix-payments` in `phoenix`, inspect `kubectl --kubeconfig .state/game-day/kubeconfig -n phoenix get podchaos -o yaml` and `kubectl --kubeconfig .state/game-day/kubeconfig -n phoenix get pods -l app=phoenix-payments`, and verify `/checkout` stays `200 OK`. Delete the `PodChaos` afterward.
2. **Network latency injection (`NetworkChaos`):**
   Apply a `NetworkChaos` (`action: delay`, `latency: "2000ms"`, `duration: "20s"`) on `app: phoenix-ledger` in `phoenix`, run a `/checkout` probe from `deploy/wren-probe` to observe `phoenix-payments`'s `1.5s` timeout fail fast with `503`, then delete the `NetworkChaos` and confirm `/checkout` recovers to `200 OK`.

## Explain It

Record concise written answers in `work/game-day/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Triage order:** Why should on-call engineers check DNS/ConfigMap targets and `EndpointSlice`s before restarting pods during a `503` incident?
2. **Probes and zero-downtime recovery:** What happens during a `PodChaos` pod kill if `replicas: 3` is set without a `readinessProbe`?
3. **PDB limits:** What disruptions does a `PodDisruptionBudget` protect against (voluntary evictions like node drains) vs not protect against (involuntary pod kills or node crashes)?
4. **DORA metrics:** How do blameless postmortems and CI manifest checks move Mean Time to Recovery (MTTR) and Change Failure Rate (CFR)?
5. **What breaks at 10x scale?** Across 50 services and 10 clusters, how do you enforce chaos blast-radius guardrails, steady-state error-budget aborts, and automated rollback?

### Predict, Try, Explain (`cnpa`, `ica`, `cnpe`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations and official Chaos Mesh / Kubernetes links live in `labs/game-day/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Incident diagnosis, remediation, and DORA metrics (`cnpa/continuous-delivery/incident-response`, `cnpa/measuring/dora-metrics`, `cnpe/observability-ops/incident-diagnosis-remediation`):**
   - *Predict:* If you fix `ConfigMap/phoenix-payments-config` without fixing `Service/phoenix-ledger`, what exact error will `/checkout` return?
   - *Try:* Inspect `kubectl --kubeconfig .state/game-day/kubeconfig -n phoenix get svc phoenix-ledger -o yaml` and `get endpointslices`.
   - *Explain:* How does pairing pre-merge manifest validation with fast declarative rollouts reduce both Change Failure Rate and MTTR?

2. **Fault injection and resilience features (`ica/traffic-management/fault-injection`, `ica/traffic-management/resilience-features`, `cnpe/architecture-infra/cost-rightsizing-scaling`):**
   - *Predict:* When `NetworkChaos` adds `2000ms` of latency to `phoenix-ledger`, why does `phoenix-payments` return `503` instead of hanging indefinitely?
   - *Try:* Run Break It step 2 and observe the response from `/checkout` before, during, and after the `NetworkChaos` delay.
   - *Explain:* How do timeouts, bounded retries with jitter, and circuit breakers prevent a slow downstream service from exhausting upstream worker threads?
