# Reference Explanations: `pca/instrumentation-exporters/client-libraries`

This file answers the **Predict, try, explain** prompts from `labs/fleet-health/README.md`.

## 1. Custom `prometheus.Registry` vs Global `prometheus.DefaultRegisterer`

### What happens with the global default registry
- `prometheus.DefaultRegisterer` and `prometheus.DefaultGatherer` are package-level singletons that come pre-populated with both the Go runtime collector (`go_*`) and the OS process collector (`process_*`).
- Registering metrics through `promauto` (default factory) or `prometheus.MustRegister(...)` registers every metric globally for the entire process.
- Two problems appear immediately in Go services and tests:
  1. **Duplicate registration panics in tests:** Calling `NewMetrics()` twice inside the same test binary panics with `duplicate metrics collector registration attempted` unless every test shares global state (which breaks test isolation and causes race conditions or cross-test contamination).
  2. **Unintended metrics leaked onto `/metrics`:** Any third-party dependency in the binary that calls `prometheus.MustRegister` inside an `init()` function silently leaks its internal metrics into your `/metrics` output.

### Why a dedicated `prometheus.NewRegistry()` is preferred
- Creating `reg := prometheus.NewRegistry()` and registering only your explicit collectors (plus `collectors.NewGoCollector()` when you want runtime metrics like `go_goroutines`) keeps metric ownership explicit and makes every unit test independent.
- `promhttp.Handler()` serves `prometheus.DefaultGatherer` (with default instrumentation on `prometheus.DefaultRegisterer`), whereas `promhttp.HandlerFor(reg, promhttp.HandlerOpts{})` serves only the specific `prometheus.Gatherer` you hand it.
- In one-shot CLI mode, `prometheus.WriteToTextfile(path, reg)` gathers only from that isolated registry and writes atomically via a temporary file plus rename.

### Official documentation
- Prometheus Go client `prometheus` package (custom registries and `WriteToTextfile`): https://pkg.go.dev/github.com/prometheus/client_golang/prometheus
- Prometheus Go client `collectors` package (`NewGoCollector`): https://pkg.go.dev/github.com/prometheus/client_golang/prometheus/collectors
- Prometheus Go client `promhttp` package (`Handler` vs `HandlerFor`): https://pkg.go.dev/github.com/prometheus/client_golang/prometheus/promhttp

## 2. Label Cardinality and Missing Initial Counter Series

### Missing initial series (`CounterVec` with `cluster` and `result`)
- A `CounterVec` in `prometheus/client_golang` does not emit a time series for a given label combination until that label combination is instantiated (via `WithLabelValues(...)` or `GetMetricWithLabelValues(...)`).
- Before `ledger-us-east` ever times out, `wren_fleet_checks_total{cluster="ledger-us-east",result="timeout"}` does not exist in `/metrics`.
- When the first timeout occurs, the series appears for the first time with value `1`. Because Prometheus `rate()` and `increase()` calculate deltas between samples present in the time window, a counter that jumps from "absent" to `1` has no prior `0` sample in the window; so `increase(wren_fleet_checks_total{result="timeout"}[5m])` can under-report or miss that very first transition until a second sample arrives.
- For small, known, bounded label sets (such as the three fixed `result` values `"healthy"`, `"unhealthy"`, `"timeout"` per configured cluster), Prometheus best practices recommend pre-initializing those label tuples to `0` at startup when alerting depends on detecting the very first failure.

### Why unbounded labels (such as `error_message`) break Prometheus
- Every unique combination of metric name plus label key/value pairs creates a separate time series in Prometheus's TSDB head block and inverted index.
- Adding an unbounded label like `error_message` (which may embed ephemeral ports, request IDs, timestamps, or varying error strings) causes cardinality explosion: memory usage grows linearly with unique errors, scrape payloads bloat, and PromQL queries slow down or OOM the Prometheus server.
- Keep labels bounded to a small, predictable domain (`cluster`, `result`), and put rich diagnostic text (`error`) in structured logs or JSON CLI output rather than metric labels.

### Official documentation
- Prometheus instrumentation best practices (avoiding missing metrics and label cardinality rules): https://prometheus.io/docs/practices/instrumentation/#avoid-missing-metrics
- Prometheus metric and label naming best practices: https://prometheus.io/docs/practices/naming/
- Prometheus `CounterVec` Go API (`GetMetricWithLabelValues` for pre-initialization): https://pkg.go.dev/github.com/prometheus/client_golang/prometheus#CounterVec
