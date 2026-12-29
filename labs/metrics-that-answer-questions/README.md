# Lab 19: Instrument Services, Write PromQL, and Alert with Prometheus (PCA) (`metrics-that-answer-questions`)

## Situation

Ledger's `phoenix-payments` service and custom `wren-queue-exporter` both expose Prometheus text-format metrics in namespace `phoenix` using standard `prometheus.io/*` pod annotations, but the cluster's Prometheus and Alertmanager instances are currently unconfigured.

Your task is to configure Prometheus (`v3.17.0`) with `kubernetes_sd_configs` and `relabel_configs`, write five core PCA PromQL queries (rates, histograms, `on`/`group_left` vector matching, `avg_over_time`, and `timestamp()`), author recording and alerting rules, and configure Alertmanager (`v0.35.1`) to deliver critical alerts to `wren-alert-sink`.

**Environment:**
- `make up LAB=metrics-that-answer-questions` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running Prometheus `v3.17.0` (with `kubernetes_sd_configs` RBAC), Alertmanager `v0.35.1`, `wren-alert-sink` in `observability`, plus `phoenix-payments` and `wren-queue-exporter` in `phoenix`. All images are pinned to verified multi-arch digests and `~/.kube/config` is untouched.
- **Measured memory:** `~695 MiB` peak (`678.9 MiB` baseline after provisioning, `694.9 MiB` after Prometheus scraping, rule evaluation, and Alertmanager delivery), measured via `docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'` on the `kind` control-plane container on Apple Silicon macOS with Colima (fits comfortably within the 3 GiB budget).

## Build

Author four configuration files under `work/metrics-that-answer-questions/config/` and apply them with `work/metrics-that-answer-questions/apply.sh`:

1. **`config/prometheus.yml`:**
   - `scrape_interval: 5s`, `evaluation_interval: 5s`, `rule_files: ["/etc/prometheus/rules/rules.yml"]`, and `alerting.alertmanagers` targeting `alertmanager.observability.svc.cluster.local:9093`.
   - Job `phoenix-pods` using `kubernetes_sd_configs` (`role: pod`, `namespaces.names: [phoenix]`) with `relabel_configs` keeping `prometheus.io/scrape=true`, rewriting `__metrics_path__` and `__address__` (`<pod_ip>:<port>`), and mapping `namespace`, `pod`, and `app` labels.
2. **`config/rules.yml`:**
   - Recording rules `phoenix:http_requests:rate1m` and `phoenix:http_request_duration_seconds:p95`.
   - Alerting rule `WrenQueueLagHigh` (`wren_queue_lag_seconds > 30`, `for: 5s`, `severity: critical`).
3. **`config/alertmanager.yml`:**
   - Route `severity="critical"` alerts to `http://wren-alert-sink.observability.svc.cluster.local:9099/webhook`.
4. **`config/queries.yaml`:**
   - Five PCA PromQL expressions: `rate_by_code`, `p95_latency`, `enriched_with_owner` (using `on(service) group_left(owner, tier)`), `avg_queue_depth` (`avg_over_time`), and `sample_freshness` (`time() - timestamp(...)`).

## Acceptance Criteria

Running `make check LAB=metrics-that-answer-questions` executes `labs/metrics-that-answer-questions/acceptance/` and verifies:

1. `Test01_KubernetesSDAndRelabelingActive`: both `phoenix-payments` and `wren-queue-exporter` are `up` in Prometheus `/api/v1/targets` with relabeled `namespace="phoenix"` and `app` labels.
2. `Test02_PromQLQueriesAndVectorMatching`: all 5 queries in `config/queries.yaml` return valid live results (`p95_latency > 0`, `enriched_with_owner` carries `owner="team-payments"` and `tier="tier-0"`, `avg_queue_depth` in `[1, 100]`, `sample_freshness` in `[0, 60]`).
3. `Test03_RecordingRulesAndAlertmanagerDelivery`: both recording rules populate live time series and Alertmanager delivers `WrenQueueLagHigh` (`severity="critical"`) to `wren-alert-sink`.

## Milestones

### Milestone 1: Kubernetes Service Discovery and Relabeling (120-180 min)
- Run `make up LAB=metrics-that-answer-questions`, author `config/prometheus.yml`, and verify both targets appear `up` via:
  ```bash
  kubectl --kubeconfig .state/metrics-that-answer-questions/kubeconfig get --raw /api/v1/namespaces/observability/services/prometheus:9090/proxy/api/v1/targets
  ```

### Milestone 2: PromQL, Recording Rules, and Alertmanager Routing (150-210 min)
- Author `config/queries.yaml`, `config/rules.yml`, and `config/alertmanager.yml`, apply with `DAYZERO_KUBECONFIG=.state/metrics-that-answer-questions/kubeconfig work/metrics-that-answer-questions/apply.sh`.
- Verify the full suite with `make check LAB=metrics-that-answer-questions`.

## Break It

After all acceptance tests pass, inject these two scenarios against your cluster and record what you observe in `work/metrics-that-answer-questions/NOTES.md`:

1. **Test vector matching without `group_left`:**
   Query Prometheus without `on(service) group_left(owner, tier)` (`sum by (service) (rate(phoenix_http_requests_total[1m])) * phoenix_service_info`) via `kubectl --kubeconfig .state/metrics-that-answer-questions/kubeconfig get --raw '/api/v1/namespaces/observability/services/prometheus:9090/proxy/api/v1/query?query=...'` and observe the empty result set caused by mismatched label sets.
2. **Verify `relabel_configs` opt-out:**
   Inspect `wren-alert-sink` in `/api/v1/targets` (absent because it lacks `prometheus.io/scrape: "true"` and lives in `observability`) and verify Alertmanager webhook delivery via `kubectl --kubeconfig .state/metrics-that-answer-questions/kubeconfig get --raw /api/v1/namespaces/observability/services/wren-alert-sink:9099/proxy/alerts`.

## Explain It

Record concise written answers in `work/metrics-that-answer-questions/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Pull vs push:** When does Prometheus's pull model beat push, and when is Pushgateway or OTLP remote-write justified (short-lived batch jobs)?
2. **Cardinality explosions:** Why can adding `user_id` or `request_id` as a Prometheus label OOM-kill Prometheus, and how do `metric_relabel_configs` and `sample_limit` protect TSDB?
3. **Counter resets and `rate()`:** Why must you use `rate()` or `increase()` on counters instead of raw subtraction, and what happens if the range window is smaller than `2 * scrape_interval`?
4. **Recording rule naming:** Why does Prometheus recommend `level:metric:operations` (such as `phoenix:http_requests:rate1m`) for recording rules?
5. **What breaks at 10x scale?** Across 50 clusters and 20 million active series, how do you combine Prometheus Agent remote-write, Thanos/Mimir long-term storage, native histograms, and HA Alertmanager gossip?

### Predict, Try, Explain (`pca`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations live in `labs/metrics-that-answer-questions/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Kubernetes service discovery and relabeling (`pca/observability/service-discovery`, `pca/fundamentals/configuration-and-scraping`):**
   - *Predict:* Why do `__meta_kubernetes_pod_*` labels disappear from scraped metrics unless explicitly copied by a `relabel_configs` rule?
   - *Try:* Inspect `/api/v1/targets` using the Milestone 1 command and compare `discoveredLabels` vs `labels`.
   - *Explain:* How does `relabel_configs` (pre-scrape) differ from `metric_relabel_configs` (post-scrape, pre-ingestion)?

2. **PromQL vector matching, histograms, and timestamps (`pca/promql/binary-operators`, `pca/promql/histograms`, `pca/promql/timestamp-metrics`):**
   - *Predict:* What happens if you run `histogram_quantile(0.95, sum by (service) (rate(phoenix_http_request_duration_seconds_bucket[1m])))` without including `le` in `sum by (...)`?
   - *Try:* Run Break It step 1 and also test `histogram_quantile` with vs without `le`.
   - *Explain:* Why must `le` be preserved in the inner aggregation for `histogram_quantile`, and why does `enriched_with_owner` need `on(service) group_left(owner, tier)`?
