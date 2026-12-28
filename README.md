# dayzero

[![CI](https://github.com/runbook-cloud/dayzero/actions/workflows/ci.yml/badge.svg)](https://github.com/runbook-cloud/dayzero/actions/workflows/ci.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/runbook-cloud/dayzero/badge)](https://scorecard.dev/viewer/?uri=github.com/runbook-cloud/dayzero)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27.5-00ADD8.svg)](docs/versions.md)

`dayzero` is an open-source practice repository for building and designing production-style systems in senior SRE and platform engineering. It includes 30 multi-session build labs, 14 timed system design rounds, and a behavioural question bank set in the fictional company **Ledger** (`phoenix-*` product services and `wren-*` platform tools).

`dayzero` complements [`runbook-cloud/sevzero`](https://github.com/runbook-cloud/sevzero): `sevzero` focuses on short, timed troubleshooting of broken Linux and Kubernetes environments, while `dayzero` focuses on designing, building, and operating systems from a starter repository to passing black-box acceptance tests.

## Quick Start

From a fresh clone, start, provision, and check Lab 1 (`fleet-health`) in three commands:

```sh
make start LAB=fleet-health
make up LAB=fleet-health
make check LAB=fleet-health
```

- `make start LAB=fleet-health` copies the starter workspace and `NOTES.md` template into `work/fleet-health/` without overwriting existing work. Read the lab brief in `labs/fleet-health/README.md`.
- `make up LAB=fleet-health` provisions the local lab environment (`kind` plus three isolated `vcluster` API servers) and writes a lab-scoped kubeconfig under `.state/fleet-health/kubeconfig` without touching `~/.kube/config`.
- `make check LAB=fleet-health` runs the black-box Go acceptance suite against `work/fleet-health/` and the running lab environment.

When you finish a session (your code in `work/fleet-health/` stays intact):

```sh
make down LAB=fleet-health
```

## Commands

| Command | Purpose |
|---|---|
| `make list` | List all 30 labs with track, level, hours, infra needs, RAM, and status. Supports `TRACK=`, `LEVEL=`, `EXAM=`, `STATUS=`. |
| `make start LAB=<name>` | Create `work/<name>/` from `labs/<name>/starter/` and `NOTES.template.md`. Refuses to overwrite existing work. |
| `make up LAB=<name>` | Provision the isolated local cluster or VM environment under `.state/<name>/` (`ROUND=1\|2` for Lab 30). |
| `make check LAB=<name>` | Run `go test -v -count=1` in `labs/<name>/acceptance/` against `work/<name>/` (optional `TEST=TestName`). |
| `make down LAB=<name>` | Tear down `dayzero-<name>` clusters, VMs, labeled Docker containers, and `.state/<name>/`. Never touches `work/<name>/`. |
| `make design NAME=<slug>` | Run a timed 45-minute system design round (opening brief, 20-minute requirement change, 45-minute scoring guide). |
| `make design-ask NAME=<slug> TOPIC="<keyword>"` | Ask a clarifying question in a second terminal while `make design` is running. |
| `make people` | Pick a random behavioural question with a 3-minute timer and reveal the scoring rubric afterward (content ships in Phase 2 after Lab 2). |
| `make verify LAB=<name>` | Maintainer check: runs starter (must fail) and solution (must pass) in an isolated `dayzero-verify-<name>` environment without touching `work/` or `~/.kube/config`. |

Example system design session (Design 1 and Design 5 are ready now):

```sh
# Terminal 1: start the timed round
make design NAME=upgrade-thousand-clusters

# Terminal 2: ask clarifying questions as needed
make design-ask NAME=upgrade-thousand-clusters TOPIC="clusters"
```

## Prerequisites

All 30 labs run locally on a 16 GB RAM machine with zero cloud accounts and zero paid services. Both `linux/amd64` and Apple Silicon macOS (`arm64`) are supported.

| Platform | Runtime Setup | 16 GB RAM Guidance |
|---|---|---|
| **Linux (`linux/amd64`)** | Native Docker Engine with cgroup v2 (`>= 24.0`), plus Lima (`v2.3.2`, `qemu`) for VM labs (3, 4, 11). | Host OS + editor uses ~2.5-3.5 GB, leaving ~11-12.5 GB for labs. Close extra browser tabs on tight labs (`>= 5 GB` RAM). |
| **Apple Silicon macOS (`arm64`)** | Colima or Lima (recommended) or Docker Desktop / OrbStack with cgroup v2 and `vz` virtualization. Example: `colima start --arch aarch64 --vm-type vz --cpu 4 --memory 9 --disk 60`. | Host OS + editor uses ~3.5-4.5 GB. Allocate 8-10 GB to your Linux container VM for tight labs (14, 20, 22, 23, 26, 27, 28, 29, 30). Stop Docker Desktop or Colima before running Lima-only VM labs (3, 4, 11). |

Base CLI tools required for Phase 1 (`fleet-health`) and framework commands (see [`docs/versions.md`](docs/versions.md) for all pinned versions and checksums):

- `go` `1.27.5`
- `make` (GNU Make `3.81+`, works with stock macOS `make`)
- `bash` (`3.2+`, works with stock macOS `bash`)
- `docker`
- `kind` `v0.33.0`
- `kubectl` `v1.37.4`
- `helm` `v4.3.3`

Additional lab-specific tools (`lima`, `tofu`, `istioctl`, `cilium`, `kyverno`, `node`/`yarn` for Lab 28, and CNPE tools for Lab 30) are only required when you run those labs. Lab 30 splits into two sequential environments (`ROUND=1`, `make down`, then `ROUND=2`) so it fits within 16 GB RAM.

## Lab Catalog (30 Labs)

Run `make list` at any time for the live table generated from `labs/*/lab.yaml`.

### Core Track (Labs 1-8)

| # | Lab | Title | Hours | Status |
|---:|---|---|---:|---|
| 1 | `fleet-health` | Check fleet health across many clusters | 3-5 | Ready |
| 2 | `write-a-controller` | Write a Kubernetes controller with finalizers and leader election | 4-6 | Planned |
| 3 | `cluster-from-scratch` | Build a three-node HA Kubernetes control plane from scratch | 6-8 | Planned |
| 4 | `pod-network-by-hand` | Build a Linux CNI pod network plugin by hand | 5-7 | Planned |
| 5 | `thousand-nodes` | Scale and tune a 1,000-node Kubernetes control plane with KWOK | 4-6 | Planned |
| 6 | `fleet-rollout` | Roll out workloads safely across a multi-cluster fleet in waves | 5-7 | Planned |
| 7 | `slo-and-alerts` | Instrument SLOs, burn-rate alerts, logs, traces, and events | 4-6 | Planned |
| 8 | `safe-canary` | Run automated Canary and Blue-Green rollouts with Argo Rollouts | 3-5 | Planned |

### Extended Track (Labs 9-18)

| # | Lab | Title | Hours | Status |
|---:|---|---|---:|---|
| 9 | `gitops-from-zero` | Build a multi-environment GitOps delivery workflow with Argo CD | 3-5 | Planned |
| 10 | `share-the-gpus` | Fair-share multi-tenant GPU queues and preemption with Kueue | 3-5 | Planned |
| 11 | `two-sites-one-service` | Route an anycast service across two sites with BGP and FRR | 5-7 | Planned |
| 12 | `game-day` | Inject faults with Chaos Mesh and run live incident remediation | 4-6 | Planned |
| 13 | `triage-assistant` | Build a guarded AI incident triage CLI with approval gates | 4-6 | Planned |
| 14 | `commit-to-cluster` | Build an end-to-end signed CI/CD pipeline from commit to cluster | 5-7 | Planned |
| 15 | `job-runner` | Build a concurrent bounded job runner and profile it with pprof | 4-6 | Planned |
| 16 | `edge-proxy` | Write a reverse proxy with rate limiting, retries, and circuit breaking | 4-6 | Planned |
| 17 | `store-that-survives` | Build a crash-safe key-value store with a WAL and snapshots | 5-8 | Planned |
| 18 | `clusters-as-code` | Provision and test local Kubernetes clusters as code with OpenTofu | 4-6 | Planned |

### Certification Track (Labs 19-30)

| # | Lab | Title | Hours | Status |
|---:|---|---|---:|---|
| 19 | `metrics-that-answer-questions` | Instrument services, write PromQL, and alert with Prometheus (PCA) | 5-7 | Planned |
| 20 | `one-request-many-signals` | Build end-to-end OpenTelemetry SDK and Collector pipelines (OTCA) | 6-8 | Planned |
| 21 | `jobs-as-graphs` | Build event-driven DAG pipelines with Argo Workflows and Events (CAPA) | 4-6 | Planned |
| 22 | `two-ways-to-reconcile` | Compare Argo CD and Flux GitOps reconciliation end-to-end (CGOA/CAPA) | 5-7 | Planned |
| 23 | `trust-between-services` | Install, upgrade, and secure workloads with Istio mTLS and JWT (ICA) | 5-7 | Planned |
| 24 | `traffic-under-control` | Master Istio traffic routing, resilience, and mesh debugging (ICA) | 5-7 | Planned |
| 25 | `network-with-identity` | Enforce Cilium eBPF networking, identity policies, Hubble, and WireGuard (CCA) | 5-7 | Planned |
| 26 | `two-clusters-one-network` | Connect clusters with Cilium Cluster Mesh, BGP Control Plane, and Egress Gateway (CCA) | 5-7 | Planned |
| 27 | `rules-that-enforce-themselves` | Write, test, and operate Kyverno admission, mutation, and image policies (KCA) | 5-7 | Planned |
| 28 | `portal-for-developers` | Configure, extend, and deploy a Backstage developer portal (CBA) | 6-8 | Planned |
| 29 | `self-service-platform` | Build a multi-tenant self-service platform with Crossplane, OpenCost, and DORA metrics (CNPA/CNPE) | 8-10 | Planned |
| 30 | `tools-you-have-never-used` | Timed two-round CNPE capstone across Flagger, Linkerd, Gatekeeper, OPA, and Tekton (CNPE) | 4-6 | Planned |

## Non-Goals

- **No `~/.kube/config` access:** `dayzero` never reads, modifies, or creates `~/.kube/config`, and never connects to your personal or work clusters.
- **No cloud accounts or paid APIs:** Every lab runs locally with open-source tools, local fixtures, and offline verification.
- **No custom orchestration engine, custom CLI, or web UI:** The grader is ordinary `go test` and the interface is a small `Makefile`.
- **Not a production deployment template:** Local configurations trim replicas, persistence, and memory caches to fit on a 16 GB laptop.
- **Not a guarantee of exam or interview results:** Passing labs measures structured practice against public curricula and engineering topics. It is not a prediction of certification or interview outcomes, and `dayzero` contains zero real exam questions.

## Spoiler Rules

To keep self-directed practice effective:

- Treat `labs/*/solution/`, `designs/*/interviewer.md`, and `people/scoring.md` as spoiler files. Do not read them until you have finished your own attempt.
- Use `make design` and `make design-ask` instead of opening `designs/*/interviewer.md` directly.
- If you use an AI coding assistant in this repository, it must follow [`AGENTS.md`](AGENTS.md): never write into `work/`, never complete stubs in `starter/`, never read `private/`, and never quote or summarise spoiler files.

## Documentation

- [`ROADMAP.md`](ROADMAP.md) - Phased delivery plan and all 14 system design rounds
- [`docs/coverage.md`](docs/coverage.md) - 14-topic interview-readiness checklist across `dayzero` and `sevzero`
- [`docs/certifications.md`](docs/certifications.md) - Generated 10-exam CNCF curriculum matrix (226 competencies)
- [`docs/versions.md`](docs/versions.md) - Single source of truth for pinned versions, multi-arch image digests, and official docs
- [`docs/architecture.md`](docs/architecture.md) - Design record, Go module isolation, kubeconfig isolation, and RAM budget
- [`docs/after-an-interview.md`](docs/after-an-interview.md) - Post-interview debrief routine and private template
- [`CONTRIBUTING.md`](CONTRIBUTING.md) - Pull request workflow, DCO sign-off, and lab/design authoring contracts
- [`AGENTS.md`](AGENTS.md) - Mandatory rules for AI coding assistants

## License

Licensed under the [Apache License, Version 2.0](LICENSE).
