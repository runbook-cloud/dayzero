# Lab 19 Notes: Instrument Services, Write PromQL, and Alert with Prometheus (PCA)

## Context

- Goal: configure Prometheus `kubernetes_sd_configs` with relabeling, write PCA PromQL queries (`rate`, `histogram_quantile`, `on`/`group_left`, `avg_over_time`, `timestamp`), author recording and alerting rules, and verify Alertmanager webhook delivery.
- Metrics exposition and discovery topology:

## Decision

- `kubernetes_sd_configs` pod annotation relabeling (`prometheus.io/scrape`, `port`, `path`) and label mapping:
- Recording rule naming (`level:metric:operations`) and Alertmanager routing (`severity: critical` -> `wren-alert-sink`):

## Options rejected

- Hardcoding pod IPs in `static_configs` instead of `kubernetes_sd_configs`:
- Adding high-cardinality labels (such as `user_id` or `request_id`) to Prometheus metrics:

## Failure modes

- Break It #1 (dropping `group_left(owner, tier)` on a many-to-one vector join and observing PromQL evaluation failure):
- Break It #2 (changing `prometheus.io/scrape` annotation to `"false"` and observing target removal in `/api/v1/targets`):
- Predict, Try, Explain (`pca`) observations:

## What I would change at 10x scale

- Scaling Prometheus across 50 clusters (federation or Prometheus Agent remote-write to Thanos/Mimir/VictoriaMetrics, cardinality limits with `metric_relabel_configs`, HA Alertmanager mesh gossip, and native histograms):
