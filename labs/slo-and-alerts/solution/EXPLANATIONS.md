# Reference Explanations: Multi-Window Burn-Rate Alerts, Alertmanager Inhibition, and Four-Signal Correlation

This file answers the **Predict, try, explain** prompts from `labs/slo-and-alerts/README.md`.

## 1. Multi-Window SLO Burn-Rate Alerting (`pca/observability/slos-slas-slis`, `pca/alerting-dashboarding/configuring-alerting-rules`)

### Why both a short window (`1m`) and a long window (`5m`) are required
- For a `99.9%` availability SLO, the error budget is `0.001` (`0.1%`). A `14.4x` burn rate (`1.44%` 5xx error ratio) consumes 2% of a 30-day error budget in 1 hour (or 100% in 50 hours), which warrants an immediate page (`severity: page`).
- Alerting on a single long window alone (`5m` or `1h`) keeps paging long after an incident has already been mitigated (poor reset time). Alerting on a single short window alone (`1m`) pages on tiny transient blips.
- Requiring **both** `ratio_rate1m > 14.4 * 0.001` AND `ratio_rate5m > 14.4 * 0.001` gives fast detection when an outage starts AND fast reset once traffic returns to healthy `200` responses.
- Precomputing SLIs in recording rules (`phoenix:http_requests:rate5m`, `phoenix:http_errors:ratio_rate5m`, `phoenix:http_request_duration_seconds:p95_5m`) follows Prometheus's `level:metric:operations` convention so dashboards and multiple alert rules reuse the exact same PromQL without repeating expensive `rate()` / `histogram_quantile()` evaluations.

### Official documentation
- Prometheus Recording Rules and Naming Best Practices: https://prometheus.io/docs/practices/rules/
- Prometheus Alerting Rules: https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/
- Google SRE Workbook (Multi-Window, Multi-Burn-Rate Alerts): https://sre.google/workbook/alerting-on-slos/

## 2. Alertmanager Routing, Grouping, and Inhibition (`pca/alerting-dashboarding/alertmanager`)

### Why `PhoenixCheckoutFastBurn` inhibits `PhoenixCheckoutSlowBurn`
- When `phoenix-checkout` has a 50% error rate, both `PhoenixCheckoutFastBurn` (`> 14.4x`, `severity: page`) and `PhoenixCheckoutSlowBurn` (`> 6x`, `severity: ticket`) evaluate true at the same time.
- Alertmanager's `inhibit_rules` block matches `source_matchers: [severity="page"]` against `target_matchers: [severity="ticket"]` where `service` and `slo` are equal. Alertmanager marks `PhoenixCheckoutSlowBurn` as `suppressed` and delivers only the `wren-pager` webhook, eliminating duplicate alert fatigue.

### Official documentation
- Alertmanager Configuration (Routes, Grouping, Inhibition): https://prometheus.io/docs/alerting/latest/configuration/

## 3. W3C Trace Context and Structured Log Correlation (`otca/api-sdk/context-propagation`, `cnpa/observability-security/observability-fundamentals`)

### Linking metrics, logs, traces, and Kubernetes Events
- **Metrics** (Prometheus pull scrape) tell you *what* is failing and how fast error budget is burning.
- **Traces** (`traceparent: 00-<trace-id>-<span-id>-01` W3C Trace Context header) propagate identity across service hops so every downstream service shares the same `trace_id` while minting its own `span_id` and recording `parent_span_id`.
- **Structured logs** (JSON lines on `stdout` carrying `trace_id`, `span_id`, `http.route`, `http.status_code`) let on-call engineers jump directly from a trace or error spike to the exact request log without regex fragile parsing.
- **Kubernetes Events** (`kubectl get events -n observability`) capture cluster-level lifecycle signals (OOMKills, image pulls, probe failures) that application logs never see when a container crashes before writing a line.

### Official documentation
- W3C Trace Context Specification (`traceparent`): https://www.w3.org/TR/trace-context/
- OpenTelemetry Signals and Context Propagation: https://opentelemetry.io/docs/concepts/context-propagation/
