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

## System Design Rounds (14 Total)

Run any ready design round with `make design NAME=<slug>` and ask clarifying questions in a second terminal with `make design-ask NAME=<slug> TOPIC="<keyword>"`.

| # | Design Slug | Title | Matching Lab(s) | Status |
|---:|---|---|---|---|
| 1 | `upgrade-thousand-clusters` | Upgrade 1,000 Kubernetes clusters safely | `fleet-rollout`, `fleet-health` | Ready |
| 2 | `multi-region-metrics` | A metrics platform for many regions | `slo-and-alerts`, `metrics-that-answer-questions` | Planned |
| 3 | `long-term-log-platform` | A log platform with cheap long-term storage | `slo-and-alerts`, `one-request-many-signals` | Planned |
| 4 | `global-traffic-edge` | Global traffic routing and an edge network | `two-sites-one-service`, `edge-proxy` | Planned |
| 5 | `distributed-cron-scheduler` | A distributed scheduler for timed jobs | `job-runner` | Ready |
| 6 | `video-sharing-backend` | A video-sharing backend | `edge-proxy`, `store-that-survives` | Planned |
| 7 | `shared-gpu-platform` | A shared GPU platform for training and serving models | `share-the-gpus`, `jobs-as-graphs` | Planned |
| 8 | `low-latency-order-system` | A low-latency order system that must not lose an order | `store-that-survives`, `edge-proxy` | Planned |
| 9 | `internal-deployment-platform` | An internal deployment platform for hundreds of teams | `self-service-platform`, `portal-for-developers`, `commit-to-cluster` | Planned |
| 10 | `rate-limiting-service` | A rate-limiting service | `edge-proxy`, `traffic-under-control` | Planned |
| 11 | `fleet-cert-secret-rotation` | Certificate and secret rotation across a fleet | `trust-between-services`, `fleet-rollout` | Planned |
| 12 | `regulated-payment-dr` | Disaster recovery for a regulated payment system | `cluster-from-scratch`, `game-day`, `two-sites-one-service` | Planned |
| 13 | `alerting-oncall-platform` | An alerting and on-call platform | `slo-and-alerts`, `triage-assistant`, `metrics-that-answer-questions` | Planned |
| 14 | `safe-config-feature-flags` | Safe configuration and feature-flag delivery | `safe-canary`, `two-ways-to-reconcile`, `fleet-rollout` | Planned |
