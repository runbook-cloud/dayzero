# Lab 6: Roll Out Workloads Safely Across a Multi-Cluster Fleet in Waves (`fleet-rollout`)

## Situation

Ledger deploys `phoenix-api` across three regional Kubernetes clusters: `ledger-staging` (canary), `ledger-us-east`, and `ledger-eu-west`. Pushing a bad release to all clusters at once turns a single broken image or bad configuration into a global outage. Ledger's platform team needs `wren-rollout`, a Go CLI that executes declarative wave-based rollouts, enforces health gates between waves, stays idempotent on retries, and halts and rolls back automatically when any wave fails.

**Environment and simulation disclosure:**
- `make up LAB=fleet-rollout` provisions one `kind` host cluster (`Kubernetes v1.37.0`) running three open-source `vcluster` (`vcluster-oss v0.38.1`, `kubernetes v1.36.8`, `coredns 1.14.2`) virtual control planes (`ledger-staging`, `ledger-us-east`, `ledger-eu-west`) backed by embedded SQLite/Kine with virtual scheduling delegated to the host `kind` node.
- Each virtual cluster exposes its HTTPS API server on a dynamically allocated `127.0.0.1` port and writes its merged kubeconfig to `.state/fleet-rollout/kubeconfig` (`0600`). Synced pods run on the host `kind` node using the pinned multi-arch `pause:3.10` image (~1 MiB per pod). `~/.kube/config` is never read or modified.
- **Measured memory:** ~1.73 GiB for the `kind` host container running 3 `vcluster-oss` control planes, CoreDNS, and synced `phoenix-api` pods (via `docker stats --no-stream`), measured on Apple Silicon macOS (`arm64`) with Colima (`linux/arm64`, Docker 29.2.1); `lab.yaml` budgets `ram_gb: 4` for headroom.

## Build

Implement `wren-rollout` inside `work/fleet-rollout` (Go module `dayzero.local/fleet-rollout`, binary package `./cmd/wren-rollout`).

### CLI Flags and Exit Codes

- `--kubeconfig <path>`: Path to multi-cluster kubeconfig. If omitted, fall back only to `KUBECONFIG`. Never read `~/.kube/config`. Exit `2` if missing, unreadable, or invalid.
- `--plan <path>`: Path to JSON rollout plan file (required). Exit `2` if missing, invalid, or referencing an unknown kubeconfig context.
- `--wave-timeout <duration>`: Maximum wait per wave for cluster readiness and Deployment convergence (default `60s`). Exit `2` if `<= 0`.
- `--poll-interval <duration>`: Polling interval during health checks (default `1s`). Exit `2` if `<= 0`.
- `--rollback-on-failure`: Boolean (default `true`). When a wave fails, halt immediately and roll back every cluster updated so far to its pre-rollout snapshot.

Exit codes:
- `0`: all waves succeeded.
- `1`: a wave failed (and rolled back if `--rollback-on-failure=true`).
- `2`: invalid flags, invalid plan, unknown cluster context, or missing kubeconfig.

### Rollout Plan JSON Contract

```json
{
  "namespace": "phoenix",
  "deployment": "phoenix-api",
  "image": "registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a",
  "replicas": 1,
  "release_version": "v1.0.0",
  "waves": [
    {"name": "canary", "clusters": ["ledger-staging"]},
    {"name": "prod-us", "clusters": ["ledger-us-east"]},
    {"name": "prod-eu", "clusters": ["ledger-eu-west"]}
  ]
}
```

### Rollout Behaviour and JSON Output

1. **Pre-flight validation:** Validate the plan and confirm every cluster context exists in `--kubeconfig` before touching any cluster.
2. **Sequential waves:** Wave `i` must succeed across all of its clusters before Wave `i+1` starts. Clusters within the same wave may update in parallel.
3. **Health gate:** For each cluster in a wave, verify `/readyz`, ensure `namespace` exists, snapshot the existing `Deployment` (if any), create or update `Deployment/<deployment>` with annotation `platform.ledger.example/release-version: <release_version>`, and wait for `observedGeneration >= generation`, `updatedReplicas == replicas`, `availableReplicas == replicas`, and `unavailableReplicas == 0`.
4. **Idempotency:** If a cluster's `Deployment` already matches `image`, `replicas`, and `release_version`, do not issue a redundant `Update` (do not bump `metadata.generation`), just verify readiness.
5. **Halt and rollback:** If any cluster in wave `k` fails within `--wave-timeout`, never touch waves `k+1..N`. When `--rollback-on-failure=true`, restore all clusters updated in waves `0..k` to their pre-rollout `image`, `replicas`, and `release_version` (or delete if newly created) and wait for rollback readiness.
6. **JSON report on `stdout`:** Print one JSON object containing `status` (`"succeeded"`, `"rolled_back"`, or `"failed"`), `release_version`, `rolled_back` (bool), and `waves` (`name`, `status`, `started_at`, `completed_at` in RFC3339Nano UTC, and per-cluster `clusters`).

## Acceptance Criteria

Run `make check LAB=fleet-rollout` to execute the black-box acceptance suite in `labs/fleet-rollout/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_BuildAndRaceClean`: `./cmd/wren-rollout` compiles cleanly with `-race`, and `go test -race -count=1 ./...` passes in your workspace.
2. `Test02_WaveOrderedRolloutV1`: A 3-wave rollout (`canary` -> `prod-us` -> `prod-eu`) exits `0`, prints valid JSON with strict sequential wave timestamps (`wave[i].completed_at <= wave[i+1].started_at`), and converges `phoenix/phoenix-api` across all three vClusters.
3. `Test03_IdempotentRerun`: Re-running the same `v1.0.0` plan exits `0` without bumping `Deployment.metadata.generation`.
4. `Test04_CanaryFailureHaltsAndRollsBack`: Rolling out a nonexistent image fails Wave 0 (`canary`), exits `1` with `status: "rolled_back"`, leaves `ledger-us-east` and `ledger-eu-west` completely untouched, and restores `ledger-staging` to `v1.0.0`.
5. `Test05_MidFleetFailureRollsBackPriorWaves`: When Wave 0 (`ledger-staging`) succeeds and Wave 1 hits an unreachable cluster, `wren-rollout` halts before Wave 2 (`ledger-eu-west`) and rolls Wave 0 back to `v1.0.0`.
6. `Test06_ValidationAndKubeconfigIsolation`: Invalid flags, unknown cluster contexts, or missing kubeconfig exit `2`, and `$HOME/.kube/config` is never read even when present.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: CLI, Plan Validation, and Isolated Multi-Cluster Clients (60-90 min)
- Parse flags, validate plan JSON, and load per-context clients strictly from `--kubeconfig` or `KUBECONFIG` without touching `~/.kube/config`.
- Verify with `make check LAB=fleet-rollout TEST='Test01|Test06'`.

### Milestone 2: Sequential Wave Execution, Health Gates, and Idempotency (60-90 min)
- Implement wave-by-wave `Deployment` rollout, `/readyz` + `Deployment` availability health gate, RFC3339Nano wave timestamps, and idempotent no-op detection.
- Verify with `make check LAB=fleet-rollout TEST='Test02|Test03'`.

### Milestone 3: Failure Halting, Snapshot Rollback, and Unit Tests (60-90 min)
- Snapshot each cluster's pre-rollout `Deployment` state before updating and roll back all previously updated waves when a wave fails.
- Write unit tests covering wave ordering and mid-fleet rollback.
- Verify the full suite with `make check LAB=fleet-rollout`.

## Break It

After all acceptance tests pass, inject these two failures against your build and record what you observe in `work/fleet-rollout/NOTES.md`:

1. **Inject a bad image at Wave 0 (`canary`):**
   Write a plan targeting `registry.k8s.io/pause:nonexistent-break-test` as `v9.0.0-bad` and run `wren-rollout --kubeconfig .state/fleet-rollout/kubeconfig --plan /tmp/bad-plan.json --wave-timeout 10s`. Confirm exit code `1`, `status: "rolled_back"`, `ledger-us-east` and `ledger-eu-west` never changed, and `kubectl --kubeconfig .state/fleet-rollout/kubeconfig --context ledger-staging -n phoenix get deploy phoenix-api -o jsonpath='{.metadata.annotations.platform\.ledger\.example/release-version}'` still returns `v1.0.0`.
2. **Simulate a regional control-plane outage during Wave 1:**
   Scale `ledger-us-east` to zero in the host `kind` cluster (`kubectl --kubeconfig .state/fleet-rollout/host.kubeconfig -n vc-ledger-us-east scale deployment/ledger-us-east --replicas=0`), run a valid `v1.1.0` rollout plan, and confirm `wren-rollout` rolls `ledger-staging` back to `v1.0.0` while leaving `ledger-eu-west` untouched. Restore `ledger-us-east` with `--replicas=1` afterward.

## Explain It

Record concise written answers in `work/fleet-rollout/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why waves?** How do sequential fleet waves limit blast radius compared to a simultaneous multi-cluster deployment, and how should bake time between waves be sized?
2. **Snapshot rollback vs `kubectl rollout undo`:** Why did we snapshot exact pre-rollout state before updating instead of blindly running `rollout undo`?
3. **Crash recovery:** If `wren-rollout` crashes mid-wave after updating `ledger-staging` but before starting `ledger-us-east`, how does idempotency let an operator resume safely?
4. **What breaks at 100+ clusters?** Where does a laptop/CI CLI push model (`wren-rollout`) break down at 100+ clusters, and how do pull-based GitOps controllers (Argo CD ApplicationSets, Flux) replace it?
5. **Health gates:** Why is `Deployment` `AvailableReplicas == Replicas` necessary but not sufficient for production release gates (what SLO metrics should also gate wave promotion)?

### Go Engineering Questions
6. **Concurrency and cancellation:** Why use `sync.WaitGroup` + `context.WithTimeout` per wave so clusters inside a wave update in parallel while waves themselves execute strictly sequentially?
7. **Interface-driven testing:** How does abstracting per-cluster Kubernetes calls behind a small Go interface let you test mid-fleet rollback deterministically in milliseconds with `go test -race`?

### Predict, Try, Explain (`cgoa/patterns/deployment-and-release`)

Work through both prompts against your live virtual fleet before reading any reference notes (reference explanations and official OpenGitOps/Argo CD/Flux documentation links live in `labs/fleet-rollout/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Wave ordering and blast radius (`cgoa/patterns/deployment-and-release`):**
   - *Predict:* During Break It step 2 (`ledger-us-east` scaled to 0), does `ledger-staging` briefly run `v1.1.0` before rolling back to `v1.0.0`? Does `ledger-eu-west` ever see `v1.1.0`?
   - *Try:* Execute Break It step 2 and inspect `metadata.generation` and `platform.ledger.example/release-version` across all three contexts afterward.
   - *Explain:* Why must every cluster in Wave `k` pass its health gate before Wave `k+1` begins?

2. **Push-based rollback vs GitOps continuous reconciliation (`cgoa/patterns/deployment-and-release`):**
   - *Predict:* If `ledger-staging` were reconciled continuously by Argo CD or Flux with auto-sync enabled from Git, what would happen 30 seconds after `wren-rollout` rolled `ledger-staging` back to `v1.0.0`?
   - *Try:* Compare `wren-rollout`'s direct API rollback against reverting a commit in Git.
   - *Explain:* How should rollbacks be executed in a GitOps-managed fleet so the reconciler helps rather than fights the rollback?
