# Lab 1: Check Fleet Health Across Many Clusters (`fleet-health`)

## Situation

Ledger runs its product services (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`, `phoenix-ledger`) across regional Kubernetes clusters (`ledger-us-east`, `ledger-eu-west`, `ledger-ap-south`). During regional incidents or network partitions, on-call engineers and automated release gates need a fast answer to a simple question: which clusters in the fleet have healthy API servers right now, and which ones are degraded or hung?

Your task is to build `wren-health`, a Go CLI and metrics server for Ledger's platform team that checks every target cluster in parallel with bounded concurrency, isolates slow or hung clusters with strict per-cluster timeouts, exits cleanly on interrupt, and exports Prometheus metrics using the official Go client library.

**Environment and simulation disclosure:**
- Your local lab environment runs one `kind` host cluster containing three open-source `vcluster` (`vcluster-oss`) virtual Kubernetes control planes (`ledger-us-east`, `ledger-eu-west`, `ledger-ap-south`) backed by embedded SQLite/Kine with virtual scheduling and CoreDNS disabled. You can scale the count with `VCLUSTERS=N make up LAB=fleet-health` (default `3`, up to `10`).
- Each virtual cluster exposes its real Kubernetes HTTPS API server on a dynamically allocated `127.0.0.1` port and writes its credentials into `.state/fleet-health/kubeconfig` (`0600`). No `vcluster` CLI or background `port-forward` process is used, and `~/.kube/config` is never read or modified.
- Acceptance tests additionally spin up local fake TLS API servers and TCP blackhole listeners on `127.0.0.1` to simulate slow responses and hung clusters deterministically.
- **Measured memory:** ~1.67 GiB total (~1.65 GiB for the `kind` host container running 3 `vcluster` control planes via `docker stats --no-stream` plus ~20 MiB RSS for `wren-health` via `/usr/bin/time -l` and `ps -o rss=`), measured on Apple Silicon macOS (`arm64`) with Colima (`linux/arm64`, Docker 29.2.1); `lab.yaml` budgets `ram_gb: 3` for headroom.

## Build

Implement `wren-health` inside `work/fleet-health` (Go module `dayzero.local/fleet-health`, binary package `./cmd/wren-health`).

### CLI Flags

Use Go's standard `flag` package and support the following flags:

- `--kubeconfig <path>`: Path to the kubeconfig file. If omitted, fall back only to the `KUBECONFIG` environment variable. Never read `~/.kube/config` or `$HOME/.kube/config`. Exit `2` if missing, empty, unreadable, invalid, or containing zero contexts.
- `--contexts <comma-list>`: Optional comma-separated list of context names to check. When omitted, check all contexts in the kubeconfig. Exit `2` if any requested context does not exist in the kubeconfig.
- `--concurrency <N>`: Positive integer (default `4`) capping the maximum number of clusters checked simultaneously. Exit `2` if `<= 0`.
- `--timeout <duration>`: Per-cluster check timeout (Go duration syntax, default `5s`). Exit `2` if `<= 0`.
- `--metrics-out <path>`: Optional file path. In one-shot mode, write Prometheus text exposition metrics to `<path>` before exiting (including when one or more clusters are unhealthy or timed out).
- `--serve <addr>`: Optional HTTP listen address (for example `127.0.0.1:9090`). When set, run in server mode instead of one-shot JSON mode: serve `GET /metrics` and `GET /healthz`, run periodic fleet checks every `--interval` without overlapping check cycles, and shut down cleanly on `SIGINT` or `SIGTERM` with no goroutine leaks.
- `--interval <duration>`: Check interval in `--serve` mode (default `2s`). Exit `2` if `<= 0`.

### Per-Cluster Health Check Behaviour

For each target context, verify the cluster API server within a single per-cluster `--timeout` budget using the cluster's TLS CA and credentials from the kubeconfig:

1. Probe API server readiness via `GET /readyz`. `api_ready` is `true` only when `/readyz` returns HTTP `200`.
2. Fetch server version via `GET /version` and read `gitVersion` as `server_version`.
3. Classify the result:
   - `healthy: true`, `status: "healthy"` when `api_ready` is `true` and `server_version` is fetched without error.
   - `healthy: false`, `status: "timeout"` when the per-cluster timeout expires before the check finishes (for example a TCP connection that accepts packets and never replies).
   - `healthy: false`, `status: "unhealthy"` for all other errors (connection refused, TLS verification error, non-200 status, malformed response).

### JSON Output (One-Shot Mode)

When `--serve` is not set, write one deterministic JSON object to `stdout` with `clusters` sorted lexicographically by `name`:

```json
{
  "checked_at": "2026-12-28T10:00:00Z",
  "summary": {
    "total": 3,
    "healthy": 3,
    "unhealthy": 0,
    "duration_ms": 42
  },
  "clusters": [
    {
      "name": "ledger-ap-south",
      "healthy": true,
      "status": "healthy",
      "latency_ms": 18,
      "api_ready": true,
      "server_version": "v1.36.8"
    }
  ]
}
```

Field rules:
- `checked_at`: RFC3339 UTC timestamp.
- `summary.total`, `summary.healthy`, `summary.unhealthy`: counts where `unhealthy` includes both `"unhealthy"` and `"timeout"` clusters.
- `summary.duration_ms`: total wall-clock milliseconds for the fleet check.
- Each element of `clusters`: `name` (string), `healthy` (bool), `status` (`"healthy"`, `"unhealthy"`, or `"timeout"`), `latency_ms` (int64 milliseconds; positive on live cluster checks), `api_ready` (bool), `server_version` (string), and `error` (string, omitted when empty).

### Prometheus Metrics

Instrument `wren-health` with `github.com/prometheus/client_golang` using a dedicated custom `prometheus.Registry` (not the global default registry) and the standard Go runtime collector:

- `wren_fleet_cluster_healthy{cluster="<name>"}` (Gauge): `1` when healthy, `0` when unhealthy or timed out.
- `wren_fleet_cluster_check_duration_seconds{cluster="<name>"}` (Histogram): check duration in seconds.
- `wren_fleet_checks_total{cluster="<name>",result="healthy|unhealthy|timeout"}` (Counter): incremented by `1` for each completed cluster check.
- `go_goroutines` (Gauge from the Go runtime collector): exposed on `/metrics` in `--serve` mode so goroutine stability under repeated timeouts can be verified directly.

In `--serve` mode, `GET /healthz` returns HTTP `200` while the HTTP server is running and ready to serve scrapes (independent of target cluster health).

### Exit Codes

- One-shot mode:
  - `0`: all target clusters are healthy.
  - `1`: one or more target clusters are unhealthy or timed out (or writing `--metrics-out` fails).
  - `2`: invalid flags, missing or unreadable kubeconfig, empty contexts, or unknown context in `--contexts`.
  - `130`: interrupted by `SIGINT` or `SIGTERM` before finishing.
- Server mode (`--serve`):
  - `0`: graceful shutdown after `SIGINT` or `SIGTERM`.
  - `1`: server startup or runtime failure.
  - `2`: invalid flags, kubeconfig, or contexts.

## Acceptance Criteria

Run `make check LAB=fleet-health` to execute the black-box acceptance suite in `labs/fleet-health/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_BuildAndRaceClean`: `./cmd/wren-health` compiles cleanly with `-race`, and `go test -race ./...` passes in your workspace.
2. `Test02_LiveFleetHealthyJSON`: Running against the live virtual fleet kubeconfig exits `0` and prints valid JSON showing `ledger-us-east`, `ledger-eu-west`, and `ledger-ap-south` sorted by name with `healthy: true`, `api_ready: true`, non-empty `server_version`, positive `latency_ms`, and accurate `summary`.
3. `Test03_ConcurrencyLimitAndParallelism`: Checking 6 delayed mock clusters with `--concurrency 2` executes in parallel (faster than serial and peak active clusters `>= 2`) while never exceeding 2 concurrent cluster checks (`<= 2`).
4. `Test04_HungClusterDoesNotDelayRest`: Checking healthy clusters alongside a TCP blackhole cluster with `--timeout 800ms --concurrency 4` finishes quickly, exits `1`, reports healthy clusters with low latency, and reports the hung cluster with `healthy: false` and `status: "timeout"`.
5. `Test05_ContextFilterAndExitCodes`: `--contexts` filters the checked clusters, invalid flags or missing kubeconfig exit `2`, and the binary never reads `~/.kube/config` even when `KUBECONFIG` is unset and `$HOME/.kube/config` exists.
6. `Test06_GracefulInterruptCtrlC`: Sending `SIGINT` while checking hung clusters with `--timeout 30s` cancels in-flight work and exits cleanly with code `130` within 2 seconds and zero race detector warnings.
7. `Test07_PrometheusMetricsExposition`: `--metrics-out` writes valid Prometheus text exposition containing `wren_fleet_cluster_healthy`, `wren_fleet_cluster_check_duration_seconds_bucket`, and `wren_fleet_checks_total` with accurate `cluster` and `result` labels.
8. `Test08_ServeModeNoGoroutineLeaks`: `--serve` exposes `/healthz` and `/metrics` across repeated check cycles with a hung blackhole cluster, keeps `go_goroutines` bounded without leaking goroutines on timeouts, and exits `0` cleanly on `SIGINT` with zero race warnings.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: Isolated Kubeconfig Loading and Single-Cluster Checks (60-90 min)
- Parse CLI flags, validate inputs, and load kubeconfig strictly from `--kubeconfig` or `KUBECONFIG` without touching `~/.kube/config`.
- Implement `/readyz` and `/version` probing over TLS for each selected context and print sorted deterministic JSON output with correct exit codes.
- Verify with `make check LAB=fleet-health TEST='Test01|Test02|Test05'`.

### Milestone 2: Bounded Concurrency and Isolated Timeouts (60-90 min)
- Add a bounded worker pool honoring `--concurrency` and per-cluster `context.WithTimeout` honoring `--timeout`.
- Distinguish timeout failures (`status: "timeout"`) from non-timeout failures (`status: "unhealthy"`), ensuring a single hung endpoint never blocks or slows other clusters.
- Verify with `make check LAB=fleet-health TEST='Test03|Test04'`.

### Milestone 3: Signal Cancellation and Prometheus Metrics File Output (60-90 min)
- Wire `SIGINT`/`SIGTERM` cancellation down into all active cluster probes so one-shot runs abort promptly with exit code `130`.
- Create a custom `prometheus.Registry`, register `wren_fleet_cluster_healthy`, `wren_fleet_cluster_check_duration_seconds`, and `wren_fleet_checks_total`, and write Prometheus text exposition to `--metrics-out`.
- Verify with `make check LAB=fleet-health TEST='Test06|Test07'`.

### Milestone 4: Long-Lived Server Mode and Leak-Free Lifecycle (60-90 min)
- Implement `--serve` and `--interval` serving `/metrics` (including the Go runtime collector) and `/healthz` with non-overlapping periodic checks.
- Reuse or cleanly close HTTP transports and wait for all workers on shutdown so `go_goroutines` stays flat under repeated timeouts and `SIGINT` exits `0`.
- Verify the full suite with `make check LAB=fleet-health`.

## Break It

After all acceptance tests pass, inject these two failures against your own build and record what you observe in `work/fleet-health/NOTES.md`:

1. **Take down one region and verify fault isolation:**
   Scale `ledger-eu-west` to zero in the host `kind` cluster (`kubectl --kubeconfig .state/fleet-health/host.kubeconfig -n vc-ledger-eu-west scale deployment/ledger-eu-west --replicas=0`), then run `wren-health --kubeconfig .state/fleet-health/kubeconfig --metrics-out /tmp/wren.prom`. Confirm exit code `1`, `ledger-us-east` and `ledger-ap-south` stay healthy with normal latency, `ledger-eu-west` reports `unhealthy`, and `/tmp/wren.prom` records `wren_fleet_cluster_healthy{cluster="ledger-eu-west"} 0`. Restore it afterward with `--replicas=1`.
2. **Observe timeout pressure in `--serve` mode:**
   Start a local TCP listener that accepts multiple connections and holds them open without replying (`python3 -c 'import socket; s=socket.create_server(("127.0.0.1",19443)); conns=[]; [conns.append(s.accept()[0]) for _ in iter(int,1)]'`). Add a context pointing to `https://127.0.0.1:19443` into a copy of `.state/fleet-health/kubeconfig`, then run `wren-health --kubeconfig <copy> --serve 127.0.0.1:9095 --interval 500ms --timeout 500ms`. Scrape `http://127.0.0.1:9095/metrics` every second for 10 seconds and watch `wren_fleet_checks_total{...,result="timeout"}` climb while `go_goroutines` stays flat.

## Explain It

Record concise written answers in `work/fleet-health/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why this design?** Why use a bounded worker pool with per-cluster `context.Context` timeouts and a custom Prometheus registry instead of one goroutine per cluster and default global metrics?
2. **Trade-offs:** What are the trade-offs between reusing one `http.Client`/`http.Transport` per cluster across `--serve` cycles versus creating a fresh client per check?
3. **What breaks at 1,000 clusters?** If Ledger scales from 3 clusters to 1,000 clusters, identify the first three bottlenecks in your current design (kubeconfig distribution, TLS/FD limits, scrape timeouts, credential expiry, metric cardinality) and how you would redesign around them.
4. **Safe rollout:** How would you roll out a new version of `wren-health` to Ledger's fleet monitoring infrastructure without triggering false fleet-outage alerts?
5. **Rollback:** If a newly rolled-out version starts leaking goroutines or misreporting healthy clusters as timed out, what signals detect it first and how do you roll back cleanly?

### Go Engineering Questions
6. **Why Go fits this tool:** Which specific Go language and standard library properties make Go a strong choice for a concurrent multi-cluster health checker and exporter?
7. **When not to use Go:** Name two realistic scenarios in Ledger's platform tooling where Go would be the wrong choice compared to another language or tool, and explain why.

### Predict, Try, Explain (`pca/instrumentation-exporters/client-libraries`)

Work through both prompts against your running `wren-health` binary before reading any reference notes (reference explanations and official `prometheus/client_golang` documentation links live in `labs/fleet-health/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Custom `prometheus.Registry` vs global `prometheus.DefaultRegisterer`:**
   - *Predict:* What changes in the `/metrics` output and in Go unit tests if you register metrics via `promauto` on `prometheus.DefaultRegisterer` instead of a fresh `prometheus.NewRegistry()` per instance? What happens when two tests in the same package instantiate your metrics collector twice?
   - *Try:* Compare the metric families emitted by `promhttp.Handler()` (default registry) against `promhttp.HandlerFor(customReg, ...)` with only your custom collectors and `collectors.NewGoCollector()`.
   - *Explain:* When should a Go library or exporter use a custom registry, and how does `promhttp.HandlerFor` differ from `promhttp.Handler`?

2. **Label cardinality and missing initial counter series:**
   - *Predict:* Before any cluster times out, does `wren_fleet_checks_total{cluster="ledger-us-east",result="timeout"}` appear in `/metrics`? What happens to a PromQL alert using `increase(wren_fleet_checks_total{result="timeout"}[5m])` the very first time a cluster transitions from zero timeouts to 1 timeout? And what would happen if someone added an `error_message` label to `wren_fleet_checks_total`?
   - *Try:* Run `wren-health` in `--serve` mode against all-healthy clusters, inspect `wren_fleet_checks_total` on `/metrics`, then trigger a timeout and inspect `/metrics` again.
   - *Explain:* Why do Prometheus client library guidelines recommend initializing known low-cardinality label combinations to `0` where practical and strictly forbidding unbounded error strings or timestamps as label values?
