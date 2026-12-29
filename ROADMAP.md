# Roadmap

`dayzero` is built in four phases. Every ready lab ships with a six-section brief, isolated starter code, black-box acceptance tests, a verified reference solution, measured memory usage, and clean teardown.

## Delivery Phases

### Phase 1: Foundation, Lab 1, and Initial Design Rounds (Current)

- Repository skeleton, Apache-2.0 license, `Makefile`, Bash 3.2 glue in `scripts/`, and small Go helpers in `tools/` (`list`, `certgen`, `practice`).
- Supply-chain hardened GitHub Actions CI (`ci.yml`, `vm-validate.yml`, `codeql.yml`, `scorecard.yml`, Dependabot).
- Complete 10-exam CNCF curriculum specs under `docs/exams/*.yaml` (226 competencies, all domain weights summing to 100%) and automated `docs/certifications.md` generation with drift checks.
- Planned metadata stubs (`labs/<name>/lab.yaml`) for Labs 2-30 so `make list` and `make certs-check` validate the full catalog from day one.
- **Lab 1 (`fleet-health`):** ready and verified end-to-end with `make verify`.
- **System Designs 1 and 5:** `upgrade-thousand-clusters` and `distributed-cron-scheduler` ready with `make design` and `make design-ask`.

### Phase 2: Core Track (Labs 2-8), Behavioural Bank, and System Designs

- Build the remaining Core labs:
  - Lab 2: `write-a-controller`
  - Lab 3: `cluster-from-scratch`
  - Lab 4: `pod-network-by-hand`
  - Lab 5: `thousand-nodes`
  - Lab 6: `fleet-rollout`
  - Lab 7: `slo-and-alerts`
  - Lab 8: `safe-canary` (including both Canary and Blue/Green progressive delivery with Argo Rollouts)
- Ship the behavioural and leadership bank under `people/` (`questions.md` with 40 questions, `scoring.md`, `story-template.md`) right after Lab 2.
- Ship two additional system design rounds alongside each new Core lab until all 14 system design rounds are ready.

### Phase 3: Extended Track (Labs 9-18)

- Build all 10 Extended labs covering GitOps, GPU sharing, multi-site BGP routing, chaos engineering, offline triage automation, CI/CD pipelines, core distributed Go systems, and infrastructure as code:
  - Lab 9: `gitops-from-zero`
  - Lab 10: `share-the-gpus`
  - Lab 11: `two-sites-one-service`
  - Lab 12: `game-day` (including live hidden-failure triage, remediation, and postmortem)
  - Lab 13: `triage-assistant`
  - Lab 14: `commit-to-cluster`
  - Lab 15: `job-runner`
  - Lab 16: `edge-proxy`
  - Lab 17: `store-that-survives`
  - Lab 18: `clusters-as-code`

### Phase 4: Certification Track (Labs 19-30)

- Build all 12 Certification labs covering PCA, OTCA, CAPA, CGOA, CNPA, ICA, CCA, KCA, CBA, and CNPE hands-on objectives:
  - Lab 19: `metrics-that-answer-questions` (PCA)
  - Lab 20: `one-request-many-signals` (OTCA)
  - Lab 21: `jobs-as-graphs` (CAPA)
  - Lab 22: `two-ways-to-reconcile` (CGOA, CAPA)
  - Lab 23: `trust-between-services` (ICA)
  - Lab 24: `traffic-under-control` (ICA)
  - Lab 25: `network-with-identity` (CCA)
  - Lab 26: `two-clusters-one-network` (CCA)
  - Lab 27: `rules-that-enforce-themselves` (KCA)
  - Lab 28: `portal-for-developers` (CBA, CNPA)
  - Lab 29: `self-service-platform` (CNPA, CNPE; includes storage tiers/quotas, OpenCost + HPA/PDB scaling, Flux-reconciled infrastructure, multi-tenant RBAC/PSA/API audit trail, and a 5-fault platform incident break-fix drill)
  - Lab 30: `tools-you-have-never-used` (CNPE; split into sequential `ROUND=1` and `ROUND=2` environments so each 2-hour, 17-task round fits comfortably within 16 GB RAM while covering Flagger, Linkerd, OPA Gatekeeper, standalone OPA, Tekton, and the rest of the official 15-tool CNPE stack)

## Progress

| # | Lab | Status | Verify | CI | Measured Memory | Notes |
|---:|---|---|---|---|---|---|
| 1 | `fleet-health` | Ready | PASS | PASS | ~1.67 GiB | 1 `kind` host + 3 `vcluster-oss` control planes + `wren-health` |
| 2 | `write-a-controller` | Ready | PASS | PASS | ~587 MiB | Single-node `kind` + `wren-operator` |
| 3 | `cluster-from-scratch` | Ready | PASS | Pending push | ~2.19 GiB used (6 GiB VM alloc) | 3 x 2 GiB Lima VMs (`cp1`..`cp3`), HA K8s `v1.37.4` from scratch |
| 4 | `pod-network-by-hand` | Ready | PASS | Pending push | ~366 MiB used (2 GiB VM alloc) | 1 x 2 GiB Lima VM, stdlib Go CNI v1.0.0 (`wren-cni`) |
| 5 | `thousand-nodes` | Ready | PASS | Pending push | ~1.15 GiB peak | Single-node `kind` + KWOK `v0.8.0` (1,000 nodes + 200-400 pods + APF) |
| 6 | `fleet-rollout` | Ready | PASS | Pending push | ~1.73 GiB | 1 `kind` host + 3 `vcluster-oss` (`ledger-staging`/`us-east`/`eu-west`) + `wren-rollout` |
| 7 | `slo-and-alerts` | Ready | PASS | Pending push | ~717 MiB | `kind` + Prometheus `v3.17.0` + Alertmanager `v0.35.1` + `phoenix-checkout` |
| 8 | `safe-canary` | Ready | PASS | Pending push | ~907 MiB | `kind` + Argo Rollouts `v1.11.0` (Canary + Blue-Green) + Prometheus `v3.17.0` |
| 9 | `gitops-from-zero` | Ready | PASS | Pending push | ~1.39 GiB | `kind` + Gitea `v28.5.0-rootless` + Argo CD `v3.6.7` (Kustomize overlays) |
| 10 | `share-the-gpus` | Ready | PASS | Pending push | ~864 MiB | `kind` + KWOK `v0.8.0` (4 x 2 H100 GPUs) + Kueue `v0.21.2` (`v1beta2`) |
| 11 | `two-sites-one-service` | Ready | PASS | Pending push | ~572 MiB used (2 GiB VM alloc) | 1 x 2 GiB Lima VM, 4-netns native FRR eBGP + ECMP anycast (`203.0.113.10/32`) |
| 12 | `game-day` | Ready | PASS | Pending push | ~1.04 GiB | `kind` + Chaos Mesh `v2.8.10` + `phoenix` incident remediation & postmortem |
| 13 | `triage-assistant` | Ready | PASS | Pending push | ~9.1 MiB CLI (~195 MiB race test) | Pure Go CLI `wren-triage` (policy allowlist, prompt-injection defense, hash-chained audit) |
| 14 | `commit-to-cluster` | Ready | PASS | Pending push | ~1.00 GiB | `kind` + local OCI registry + Trivy `v0.77.0` + Cosign `v3.1.7` + Kyverno `v1.20.0` (`ImageValidatingPolicy`) |
| 15 | `job-runner` | Ready | PASS | Pending push | ~25 MiB footprint (~204 MiB race test) | Pure Go bounded worker pool (`wren-jobs`), `429` backpressure, retries/DLQ, `pprof`, drain |
| 16 | `edge-proxy` | Ready | PASS | Pending push | ~26 MiB footprint (~197 MiB race test) | Pure Go reverse proxy (`wren-edge`), token-bucket RL, idempotent retries, circuit breaker |
| 17 | `store-that-survives` | Ready | PASS | Pending push | ~27 MiB footprint (~196 MiB race test) | Pure Go crash-safe KV store (`wren-kv`), CRC32 WAL + fsync, torn-tail recovery, atomic snapshots |
| 18 | `clusters-as-code` | Ready | PASS | Pending push | ~614 MiB | `kind` + OpenTofu (`modules/tenant`, `tofu test` mocks, isolated state, drift remediation) |
| 19 | `metrics-that-answer-questions` | Ready | PASS | Pending push | ~695 MiB | `kind` + Prometheus `v3.17.0` (`kubernetes_sd_configs`, PromQL, rules) + Alertmanager `v0.35.1` |
| 20 | `one-request-many-signals` | Ready | PASS | Pending push | ~677 MiB | `kind` + OTel Collector `v0.167.0` (`traces`/`metrics`/`logs`, W3C `traceparent`, PII redaction) |
| 21 | `jobs-as-graphs` | Ready | PASS | Pending push | ~1.36 GiB | `kind` + Argo Workflows `v4.1.8` (DAG/`withParam`) + Argo Events `v1.9.14` (JetStream) |
| 22 | `two-ways-to-reconcile` | Ready | PASS | Pending push | ~1.55 GiB | `kind` + Gitea `v28.5.0-rootless` + Argo CD `v3.6.7` + Flux `v2.10.2` (Kustomize, drift self-heal) |
| 23 | `trust-between-services` | Ready | PASS | Pending push | ~958 MiB | `kind` + Istio `1.32.2` (`base`/`istiod` Helm), `STRICT` mTLS, JWT `RequestAuthentication`, L7 `AuthorizationPolicy` |
| 24 | `traffic-under-control` | Ready | PASS | Pending push | ~1.04 GiB | `kind` + Istio `1.32.2` (`REGISTRY_ONLY`, DNS capture), `VirtualService`, `DestinationRule`, `outlierDetection`, `ServiceEntry` |
| 25 | `network-with-identity` | Ready | PASS | Pending push | ~1019 MiB | `kind` `v1.36.4` + Cilium `v1.20.6` (eBPF KPR, Hubble, L7 Envoy `CiliumNetworkPolicy`) |
| 26 | `two-clusters-one-network` | Ready | PASS | Pending push | ~2.16 GiB | 2 x `kind` `v1.36.4` + Cilium `v1.20.6` Cluster Mesh (global Service failover, BGP v2, Egress Gateway) |
| 27 | `rules-that-enforce-themselves` | Ready | PASS | Pending push | ~1.13 GiB | `kind` + Kyverno `v1.20.0` (`ValidatingPolicy`, `PolicyException`, `MutatingPolicy`, `GeneratingPolicy`, `DeletingPolicy`, `kyverno test`) |
| 28 | `portal-for-developers` | Ready | PASS | Pending push | ~613 MiB | `kind` + Node 24 TypeScript `wren-portal` (layered `app-config`, Backstage catalog/relations, `wren-readiness` plugin) |
| 29 | `self-service-platform` | Ready | PASS | Pending push | ~938 MiB | `kind` + API audit log + Flux `v2.10.2` + PSA/RBAC/StorageClass + CEL `PlatformApp` CRD + FinOps/DORA + 5-fault drill |
| 30 | `tools-you-have-never-used` | Ready | PASS | Pending push | ~1.04 GiB (R1) / ~983 MiB (R2) | 2-round CNPE capstone: Gatekeeper/OPA/Tekton (R1) + Istio/Flagger/Prometheus (R2) |

### Must test on Mac

- None

## System Design Rounds (14 Total)

Run any ready design round with `make design NAME=<slug>` and ask clarifying questions in a second terminal with `make design-ask NAME=<slug> TOPIC="<keyword>"`.

| # | Design Slug | Title | Matching Lab(s) | Status |
|---:|---|---|---|---|
| 1 | `upgrade-thousand-clusters` | Upgrade 1,000 Kubernetes clusters safely | `fleet-rollout`, `fleet-health` | Ready |
| 2 | `multi-region-metrics` | A metrics platform for many regions | `slo-and-alerts`, `metrics-that-answer-questions` | Ready |
| 3 | `long-term-log-platform` | A log platform with cheap long-term storage | `slo-and-alerts`, `one-request-many-signals` | Ready |
| 4 | `global-traffic-edge` | Global traffic routing and an edge network | `two-sites-one-service`, `edge-proxy` | Ready |
| 5 | `distributed-cron-scheduler` | A distributed scheduler for timed jobs | `job-runner` | Ready |
| 6 | `video-sharing-backend` | A video-sharing backend | `edge-proxy`, `store-that-survives` | Ready |
| 7 | `shared-gpu-platform` | A shared GPU platform for training and serving models | `share-the-gpus`, `jobs-as-graphs` | Ready |
| 8 | `low-latency-order-system` | A low-latency order system that must not lose an order | `store-that-survives`, `edge-proxy` | Ready |
| 9 | `internal-deployment-platform` | An internal deployment platform for hundreds of teams | `self-service-platform`, `portal-for-developers`, `commit-to-cluster` | Ready |
| 10 | `rate-limiting-service` | A rate-limiting service | `edge-proxy`, `traffic-under-control` | Ready |
| 11 | `fleet-cert-secret-rotation` | Certificate and secret rotation across a fleet | `trust-between-services`, `fleet-rollout` | Ready |
| 12 | `regulated-payment-dr` | Disaster recovery for a regulated payment system | `cluster-from-scratch`, `game-day`, `two-sites-one-service` | Ready |
| 13 | `alerting-oncall-platform` | An alerting and on-call platform | `slo-and-alerts`, `triage-assistant`, `metrics-that-answer-questions` | Ready |
| 14 | `safe-config-feature-flags` | Safe configuration and feature-flag delivery | `safe-canary`, `two-ways-to-reconcile`, `fleet-rollout` | Ready |
