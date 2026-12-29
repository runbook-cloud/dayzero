# Lab 19 Reference Explanations: Instrument Services, Write PromQL, and Alert with Prometheus (PCA)

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/metrics-that-answer-questions/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. Kubernetes Service Discovery and Relabeling (`pca/observability/service-discovery`, `pca/fundamentals/configuration-and-scraping`)

- **How `relabel_configs` transforms `__meta_*` labels before scraping:**
  `kubernetes_sd_configs` (`role: pod`) discovers every pod in namespace `phoenix` and populates temporary `__meta_kubernetes_pod_*` labels. The `keep` rule filters strictly to pods annotated `prometheus.io/scrape: "true"`; `replace` rules rewrite `__metrics_path__` and `__address__` (`<pod_ip>:<port>`) and promote `namespace`, `pod`, and `app` into permanent target labels. Any label still starting with `__` is dropped before scraping.
- **Why pull-based SD beats static configs in Kubernetes:**
  Pod IPs change on every rollout or restart. Pull-based service discovery automatically tracks new pods and removes terminated pods without editing Prometheus config files, while exposing `up{job="phoenix-pods"}` automatically for target health monitoring.
- **Official references:**
  - Prometheus Configuration (`kubernetes_sd_configs` & `relabel_configs`): https://prometheus.io/docs/prometheus/latest/configuration/configuration/

### 2. PromQL Vector Matching, Histograms, and Timestamps (`pca/promql/binary-operators`, `pca/promql/histograms`, `pca/promql/timestamp-metrics`)

- **Why `on(service) group_left(owner, tier)` is needed for metadata enrichment:**
  `sum by (service) (rate(phoenix_http_requests_total[1m]))` has only `{service="phoenix-payments"}`, while `phoenix_service_info` has `{service="phoenix-payments", owner="team-payments", tier="tier-0", ...}`. Without `on(service)`, Prometheus requires identical label sets on both sides and returns an empty vector. `group_left(owner, tier)` declares a many-to-one join and copies `owner` and `tier` from the right-hand info metric onto the left-hand result.
- **Why `histogram_quantile` requires `sum by (le)` over `rate(..._bucket[1m])`:**
  Prometheus histogram buckets are cumulative counters. Taking `rate()` first handles counter resets and computes per-bucket request rates over the window, and preserving the `le` ("less than or equal") label lets `histogram_quantile(0.95, ...)` interpolate the 95th percentile across buckets.
- **What `time() - timestamp(metric)` measures:**
  `timestamp(v)` returns the Unix epoch timestamp of the latest scraped sample in `v`; subtracting it from `time()` gives sample staleness in seconds.
- **Official references:**
  - PromQL Operators & Vector Matching: https://prometheus.io/docs/prometheus/latest/querying/operators/
  - Histograms and Summaries: https://prometheus.io/docs/practices/histograms/
