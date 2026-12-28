# dayzero Architecture

Status: accepted.

## Overview

`dayzero` is an open-source practice repository for building and designing production-style infrastructure, Kubernetes platforms, observability pipelines, and distributed Go services on a local 16 GB RAM laptop. It complements `runbook-cloud/sevzero` (which focuses on short, timed troubleshooting) by providing multi-session build labs, timed system design drills, and behavioural practice.

## Shared Fictional Universe

`dayzero` shares the same fictional company and naming conventions as `runbook-cloud/sevzero`:

- **Company:** Ledger
- **Product services:** `phoenix-*` (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`, `phoenix-ledger`, `phoenix-worker`, `phoenix-notify`)
- **Platform tools and CLIs:** `wren-*` (`wren-health`, `wren-operator`, `wren-cni`, `wren-rollout`, `wren-triage`, `wren-jobs`, `wren-proxy`, `wren-kv`, `wren-portal`)
- **Logical fleet cluster names inside labs:** `ledger-us-east`, `ledger-eu-west`, `ledger-ap-south`, `ledger-staging`, `ledger-prod`

Underlying host infrastructure resources (Docker containers, `kind` clusters, Lima VMs) always carry the `dayzero-<lab>` or `dayzero-verify-<lab>` prefix and `dev.dayzero.*` Docker labels so `dayzero` and `sevzero` (`sev-*`, `dev.sevzero.*`) coexist cleanly on the same machine without collisions.

## Why There Is No Engine

### Why `sevzero`'s engine is not reused

1. Every engine package in `runbook-cloud/sevzero` lives under `internal/` and is not importable by external Go modules.
2. `sevzero` is designed for short, timed break-fix sessions with tight hardcoded command timeouts (2 to 6 minutes). `dayzero` labs are multi-session builds (2 to 10 hours) with multi-component platform stacks whose environments must persist across terminal sessions and laptop sleep cycles.

### Why `dayzero` does not introduce a new engine

Building a custom orchestration engine or standalone CLI would shift maintenance effort away from lab content. Instead, `dayzero` keeps its entire framework to roughly 1,180 non-blank, non-comment lines of code (excluding tests) with zero engine and zero standalone CLI:

```text
Makefile (~81 LOC, GNU Make 3.81+)
  |-- scripts/*.sh (~236 LOC, Bash 3.2 thin glue)
  |     |-- lib.sh, start.sh, up.sh, down.sh, check.sh, verify.sh
  |     `-- delegates cluster/VM setup to labs/<name>/env/{up,down,reset}.sh
  |-- tools/*/main.go (~865 LOC, three small Go helpers run via `go run`)
  |     |-- list/      reads labs/*/lab.yaml, renders table and field queries
  |     |-- certgen/   validates docs/exams/*.yaml and generates docs/certifications.md
  |     `-- practice/  stdlib-only timers, spoiler-safe design-ask, loopback freeport
  `-- Grader: ordinary `go test -v -count=1 -timeout <lab>` inside labs/<name>/acceptance/
```

Key properties of this design:

- **No binary installation step:** `Makefile` invokes `tools/` via `go run`, which uses Go's local build cache.
- **No test caching traps:** `make check` and `make verify` always pass `-count=1` to `go test` so Go never returns a cached result when `work/<lab>` or live cluster state changed.
- **Per-lab timeouts:** Each lab sets `test_timeout` in `lab.yaml` (default `5m`, maximum `10m`) rather than enforcing one global short timeout.
- **Single source of truth:** `labs/<name>/lab.yaml` drives `make list`, `scripts/*.sh` (via `tools/list -query`), `tools/certgen`, and CI job planning.

## Isolated Per-Lab Go Module Layout

There is no repository-root `go.mod` and no `go.work`:

```text
tools/go.mod                       # module github.com/runbook-cloud/dayzero/tools
labs/<lab>/acceptance/go.mod       # module github.com/runbook-cloud/dayzero/labs/<lab>/acceptance
labs/<go-lab>/starter/go.mod       # module dayzero.local/<lab>  (copied to work/<lab>/go.mod)
labs/<go-lab>/solution/go.mod      # module dayzero.local/<lab>  (standalone reference)
```

Putting a single `go.mod` at the root of a lab would break standalone builds in `work/<lab>`, mix acceptance-only dependencies (`k8s.io/client-go`) into pure-Go starters, and leak `solution/` imports (spoilers) into `starter/`. Separate modules guarantee:

1. `work/<lab>` compiles and tests cleanly on its own after `make start LAB=<lab>`.
2. Dependencies in one lab never affect any other lab.
3. `starter/` never reveals which packages `solution/` imports.
4. Non-Go infrastructure labs omit `starter/go.mod` and `solution/go.mod` while still running Go black-box tests from `acceptance/go.mod`.

## Four Black-Box Grading Archetypes

Every lab is graded purely by observable behaviour using ordinary `go test` in `labs/<name>/acceptance/`:

| Archetype | Labs | Grading Method |
|---|---|---|
| **1. Go CLI, service, or storage** | 1, 6, 13, 15, 16, 17 | Compiles `DAYZERO_WORK_DIR` with `go build -race` into `t.TempDir()`, runs `go test -race ./...` in `DAYZERO_WORK_DIR`, then exercises the compiled binary against `DAYZERO_KUBECONFIG`, local fake TLS/TCP servers, deterministic mock LLM fixtures, or crash/recovery signals (`SIGINT`, `SIGKILL`). |
| **2. Kubernetes controller or operator (Go)** | 2, 29 | Compiles the controller with `-race`, applies CRDs from `DAYZERO_WORK_DIR`, runs two replicas to verify leader election failover, reconciles CRs, and asserts `status.conditions` and finalizer cleanup via `client-go`. |
| **3. Linux kernel, VM, or networking (Lima)** | 3, 4, 11 | Uses `client-go` and `limactl shell` against named Lima VMs. Lab 4 detects the guest architecture (`uname -m`), cross-compiles the learner Go CNI plugin (`GOOS=linux GOARCH=<arch> CGO_ENABLED=0`), copies it into the VM, and verifies real Linux `netns`/`veth`/`bridge` setup and teardown. Lab 11 verifies FRR BGP sessions and VIP failover via `vtysh`. |
| **4. Platform, GitOps, mesh, observability, IaC, and Backstage** | 5, 7-10, 12, 14, 18-28, 30 | Queries live cluster state via `client-go`, HTTP endpoints on `127.0.0.1` ports recorded in `$DAYZERO_STATE_DIR/ports.env`, and CLI tools (`tofu`, `kyverno test`, `istioctl`, `cilium`, `promtool`). For Lab 28 (TypeScript/React Backstage), Go `acceptance/` runs `yarn tsc --noEmit` and checks live Backstage HTTP APIs (`/api/catalog/entities` and custom backend endpoints). |

## Four-Layer `~/.kube/config` Isolation

`dayzero` must never read, modify, or create `~/.kube/config`. Isolation is enforced at four layers:

1. **Allowlisted script environment and explicit flags:** `scripts/lib.sh` unsets any inherited `KUBECONFIG` and `KUBECACHEDIR`, creates `.state/<lab>` (`0700`), and exports `DAYZERO_KUBECONFIG`, `KUBECONFIG`, and `KUBECACHEDIR` pointing inside `.state/<lab>`. Every `kind` (including `kind delete cluster`), `kubectl`, and `helm` invocation passes `--kubeconfig` explicitly. When a state kubeconfig is already absent during teardown, `down.sh` passes a temporary empty file path so `kind delete cluster` cannot fall back to `~/.kube/config`.
2. **Explicit Go test loading:** Acceptance tests load kubeconfigs exclusively through `clientcmd.BuildConfigFromFlags("", os.Getenv("DAYZERO_KUBECONFIG"))` and fail immediately if the variable is empty (when a cluster is required) or points inside `$HOME/.kube`.
3. **CI static grep guard:** The CI `hygiene` job rejects references to `~/.kube/config`, `$HOME/.kube`, `UserHomeDir` with `kube`, or `NewDefaultClientConfigLoadingRules` in executable code (`Makefile`, `scripts/`, `tools/`, `labs/`), allowing only explicitly marked guard lines and tests.
4. **Pre/post checksum check in `make verify`:** `scripts/verify.sh` records the existence and SHA-256 hash of `~/.kube/config` before provisioning and asserts in its cleanup trap that the file is completely unchanged afterward.

## Dynamic `127.0.0.1` Loopback Port Allocation

Labs that expose local endpoints (such as vCluster API servers or HTTP dashboards) never bind to `0.0.0.0` and never hardcode fixed host ports:

- `tools/practice freeport <N>` opens `N` ephemeral TCP listeners on `127.0.0.1:0`, records the assigned loopback ports, closes the listeners, and prints them.
- `up.sh` persists the chosen ports to `$DAYZERO_STATE_DIR/ports.env` and renders `kind` `extraPortMappings` with `listenAddress: "127.0.0.1"`.
- For multi-cluster labs (`vcluster-oss` in Labs 1, 6, and 22), virtual clusters expose HTTPS via `NodePort` mapped through `kind` `extraPortMappings` with `controlPlane.proxy.extraSANs: ["127.0.0.1", "localhost"]` and `exportKubeConfig.server: "https://127.0.0.1:<port>"`. This removes any need for background `kubectl port-forward` processes so kubeconfigs survive across terminal sessions and laptop sleep.

## Learner Isolation vs Maintainer Verification (`dayzero-<lab>` vs `dayzero-verify-<lab>`)

- **Learner sessions** use `work/<lab>/` (never overwritten by `make start`, never deleted by `make down`), `.state/<lab>/`, and cluster/VM prefix `dayzero-<lab>`.
- **Maintainer and CI verification (`make verify LAB=<lab>`)** runs in a fresh temporary directory with `DAYZERO_CLUSTER_PREFIX=dayzero-verify-<lab>`, `DAYZERO_STATE_DIR=<tmp>/state`, and newly probed loopback ports. It never reads or modifies `work/<lab>`, `.state/<lab>`, or a running `dayzero-<lab>` environment.
- `scripts/verify.sh` registers `trap cleanup EXIT INT TERM` to tear down `dayzero-verify-<lab>` and remove temporary directories unconditionally, then executes:
  1. **Phase A (Starter must fail):** runs `acceptance/` against a copy of `starter/` and fails verification if tests pass.
  2. **Reset:** runs `labs/<lab>/env/reset.sh` if present, or tears down and reprovisions when `verify_clean_reprovision: true`.
  3. **Phase B (Solution must pass):** runs `labs/<lab>/solution/apply.sh` if present, then runs `acceptance/` against a copy of `solution/` and fails verification if any test fails.

## 16 GB RAM Budget and Lab 30 Split

Every lab is scoped to run on a 16 GB RAM laptop (accounting for ~3.5-4.5 GB host OS and editor overhead on macOS Apple Silicon and ~2.5-3.5 GB on Linux):

- **20 labs** fit comfortably (at or under 8.5 GB combined host + lab RAM).
- **10 labs** are tight (8.5-11.5 GB combined) and enforce specific memory controls:
  - **Lab 30 (`tools-you-have-never-used`):** Running all 15 CNPE tools in one cluster would exceed 16 GB RAM and cause mesh/policy conflicts. It splits cleanly into two sequential environments (`make up LAB=tools-you-have-never-used ROUND=1`, `make down`, then `ROUND=2`), keeping each round at ~4.5-5.8 GB lab RAM.
  - **Loki (`v3.7.11` / chart `22.8.0`):** Explicitly disables `chunksCache` (8 GiB default) and `resultsCache` (1 GiB default) in `Monolithic` mode, reducing Loki from >9 GiB to ~150-300 MiB.
  - **vCluster OSS (`v0.38.1`):** Runs embedded SQLite/Kine with `telemetry.enabled: false`, `scheduler.enabled: false`, and `persistence.volumeClaim.enabled: false` (~400-700 MiB per vCluster).
  - **Lab 3 (`cluster-from-scratch`):** Uses three 2 GB untainted control-plane Lima VMs (6 GB total) rather than a fourth worker VM; macOS 16 GB users stop Docker Desktop during Lima-only labs.
  - **Lab 28 (`portal-for-developers`):** Builds the Backstage TypeScript bundle and container image with `NODE_OPTIONS="--max-old-space-size=3072"` before `make up` so webpack build peak never overlaps `kind`.
  - **Lab 29 (`self-service-platform`):** Uses Crossplane v2 local providers only (`provider-kubernetes`, `provider-helm`), Flux `source`+`kustomize`, single-replica Kyverno, trimmed Prometheus, and `kind`'s built-in `local-path` StorageClass.

## Portability: `linux/amd64` and Apple Silicon `arm64`

- **Container images:** Every image pinned in `env/` manifests and Helm values uses a top-level multi-arch manifest-list or OCI index digest containing both `linux/amd64` and `linux/arm64`.
- **Docker runtimes on macOS:** Tested and documented for Apple Silicon using Colima, Lima, OrbStack, or Docker Desktop with cgroup v2 and 8-10 GB allocated to the Linux VM for tight labs.
- **Lima VMs:** Templates select `vmType: vz` on macOS and `vmType: qemu` on Linux, use rootless built-in `user-v2` networking (no `sudo socket_vmnet`), and pin SHA-256 checksums for both `amd64` and `arm64` Ubuntu 26.04 LTS cloud images.
- **Host scripts and Make:** All scripts are Bash 3.2 compatible (`shellcheck -S style`, portable `cp -Rp`, `sha256sum` with `shasum -a 256` fallback, zero `| grep -q`), and `Makefile` works on stock macOS GNU Make 3.81.

## Spoiler-Safe Practice Format

System design rounds (`designs/<name>/`) keep the opening brief in `README.md` (zero markers, zero facts) and hide interviewer data in `interviewer.md` inside three paired HTML comment blocks:

- `<!-- dayzero:facts -->` ... `<!-- /dayzero:facts -->`
- `<!-- dayzero:change -->` ... `<!-- /dayzero:change -->`
- `<!-- dayzero:scoring -->` ... `<!-- /dayzero:scoring -->`

`make design` displays only `README.md`, reveals `dayzero:change` at minute 20 (or when the learner types `next`), and reveals `dayzero:scoring` at minute 45. `make design-ask` is stateless (safe in a second terminal), reads only `dayzero:facts`, matches topic keys and aliases, and on a miss never lists available hidden topics so the learner still has to think of the right clarifying questions.
