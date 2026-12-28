# Lab 7: Instrument SLOs, Burn-Rate Alerts, Logs, Traces, and Events (`slo-and-alerts`)

## Situation

Ledger's `phoenix-checkout` service carries a `99.9%` availability SLO (`0.001` error budget) and a `250ms` p95 latency SLO. Previously, on-call engineers were woken up by noisy static alerts while subtle error-budget burns slipped past unnoticed, and debugging a failed checkout meant guessing across uncorrelated logs and metrics.

Your task is to configure Prometheus (`v3.17.0`), Alertmanager (`v0.35.1`), SLI/SLO recording rules, multi-window burn-rate alerting rules, Alertmanager routing and inhibition, and a Grafana SLO dashboard for `phoenix-checkout`, and verify end-to-end correlation across metrics, structured logs, W3C `traceparent` headers, and Kubernetes Events.

**Environment and simulation disclosure:**
- `make up LAB=slo-and-alerts` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running `phoenix-checkout` (instrumented HTTP service with `/checkout`, `/metrics`, W3C `traceparent` propagation, JSON logs, and `/admin/error-rate` + `/admin/latency` fault controls), `wren-alert-sink` (local Alertmanager webhook receiver), Prometheus `v3.17.0`, and Alertmanager `v0.35.1`, all pinned to verified multi-arch image digests and exposed on dynamically allocated `127.0.0.1` ports recorded in `.state/slo-and-alerts/ports.env`. `~/.kube/config` is never read or modified.
- Instead of paging an external on-call provider (PagerDuty/Opsgenie), Alertmanager routes webhooks to the in-cluster `wren-alert-sink` receiver so delivery and inhibition are verified deterministically offline.
- **Measured memory:** ~717 MiB total for the `kind` container running Prometheus `v3.17.0`, Alertmanager `v0.35.1`, `phoenix-checkout`, and `wren-alert-sink` (via `docker stats --no-stream`), measured on Apple Silicon macOS (`arm64`) with Colima (`linux/arm64`, Docker 29.2.1); `lab.yaml` budgets `ram_gb: 3` for headroom.

## Build

Author your observability configuration inside `work/slo-and-alerts/` and apply it via `work/slo-and-alerts/apply.sh`:

### 1. Prometheus Scrape and Alerting Config (`config/prometheus.yml`)

- Set `scrape_interval: 2s` and `evaluation_interval: 2s`.
- Load rule files from `/etc/prometheus/rules/*.yml`.
- Configure `alerting.alertmanagers` pointing to `alertmanager.observability.svc.cluster.local:9093`.
- Scrape both `prometheus` (`localhost:9090`) and `phoenix-checkout` (`phoenix-checkout.observability.svc.cluster.local:8080`).

### 2. SLI/SLO Recording Rules and Multi-Window Burn-Rate Alerts (`config/slo-rules.yml`)

Define recording rules (`interval: 2s`):
- `phoenix:http_requests:rate5m`: `sum by (service) (rate(phoenix_http_requests_total[5m]))`
- `phoenix:http_errors:ratio_rate5m`: 5-minute 5xx error ratio (`code=~"5.."`)
- `phoenix:http_errors:ratio_rate1m`: 1-minute 5xx error ratio (`code=~"5.."`)
- `phoenix:http_request_duration_seconds:p95_5m`: 5-minute p95 request latency via `histogram_quantile(0.95, ...)`

Define alerting rules (`interval: 2s`, `for: 4s`):
- `PhoenixCheckoutFastBurn` (`severity: page`, `slo: availability`): fires when **both** `phoenix:http_errors:ratio_rate1m > (14.4 * 0.001)` and `phoenix:http_errors:ratio_rate5m > (14.4 * 0.001)`.
- `PhoenixCheckoutSlowBurn` (`severity: ticket`, `slo: availability`): fires when `phoenix:http_errors:ratio_rate5m > (6 * 0.001)`.
- `PhoenixCheckoutHighLatency` (`severity: warning`, `slo: latency`): fires when `phoenix:http_request_duration_seconds:p95_5m > 0.25`.

### 3. Alertmanager Routing and Inhibition (`config/alertmanager.yml`)

- Route `severity="page"` to receiver `wren-pager` (`http://wren-alert-sink.observability.svc.cluster.local:9099/alerts?receiver=pager`, `send_resolved: true`) and default/ticket alerts to `wren-ticket` (`http://wren-alert-sink.observability.svc.cluster.local:9099/alerts?receiver=ticket`).
- Add an inhibition rule where `severity="page"` suppresses `severity="ticket"` when `service` and `slo` match.

### 4. SLO Dashboard (`config/slo-dashboard.json`)

Author a valid Grafana dashboard JSON with a non-empty `title` and at least 4 panels querying `phoenix:http_requests:rate5m`, `phoenix:http_errors:ratio_rate5m`, `phoenix:http_request_duration_seconds:p95_5m`, and remaining error budget (`1 - (phoenix:http_errors:ratio_rate5m / 0.001)`).

## Acceptance Criteria

Run `make check LAB=slo-and-alerts` to execute the black-box acceptance suite in `labs/slo-and-alerts/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_PrometheusTargetsAndRecordingRules`: Prometheus scrapes `phoenix-checkout` (`health == "up"`) and evaluates `phoenix:http_requests:rate5m`, `phoenix:http_errors:ratio_rate5m`, and `phoenix:http_request_duration_seconds:p95_5m`.
2. `Test02_TraceContextAndStructuredLogCorrelation`: `GET /checkout` propagates W3C `traceparent` (preserving `trace_id` with a new child `span_id`) and emits a matching structured JSON log line in `phoenix-checkout` pod logs.
3. `Test03_BurnRateAlertFiresUnderInjectedErrors`: Injecting 50% 5xx errors fires `PhoenixCheckoutFastBurn` in Prometheus.
4. `Test04_AlertmanagerRoutingAndInhibition`: Alertmanager marks `PhoenixCheckoutFastBurn` `active`, suppresses `PhoenixCheckoutSlowBurn` via inhibition, and delivers the `wren-pager` webhook to `wren-alert-sink`.
5. `Test05_AlertResolvesWhenErrorsStop`: Resetting error rate to `0` and sending healthy traffic resolves `PhoenixCheckoutFastBurn` promptly.
6. `Test06_SLODashboardJSONValid`: `config/slo-dashboard.json` is valid JSON with `>= 4` panels covering all required SLI/SLO PromQL expressions.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: Prometheus Scraping, Recording Rules, and Trace-Log Correlation (60-90 min)
- Author `config/prometheus.yml` and the four SLI/SLO recording rules in `config/slo-rules.yml`, apply them, and inspect live targets and W3C `traceparent` JSON logs.
- Verify with `make check LAB=slo-and-alerts TEST='Test01|Test02'`.

### Milestone 2: Multi-Window Burn-Rate Alerts and Alertmanager Inhibition (60-90 min)
- Add `PhoenixCheckoutFastBurn`, `PhoenixCheckoutSlowBurn`, and `PhoenixCheckoutHighLatency` alerting rules and `config/alertmanager.yml` routing + inhibition.
- Verify with `make check LAB=slo-and-alerts TEST='Test03|Test04|Test05'`.

### Milestone 3: SLO Dashboard JSON and End-to-End Verification (60-90 min)
- Author `config/slo-dashboard.json` covering request rate, 5xx ratio, p95 latency, and remaining error budget.
- Verify the full suite with `make check LAB=slo-and-alerts`.

## Break It

After all acceptance tests pass, inject these two failures against your live stack (source `.state/slo-and-alerts/ports.env` first) and record what you observe in `work/slo-and-alerts/NOTES.md`:

1. **Inject a 5xx outage and watch burn-rate firing + inhibition:**
   Run `curl -sS -X POST "http://127.0.0.1:${APP_PORT}/admin/error-rate?rate=0.5"`, send 30 requests (`for i in $(seq 1 30); do curl -sS -o /dev/null "http://127.0.0.1:${APP_PORT}/checkout"; done`), and query Alertmanager (`curl -sS "http://127.0.0.1:${AM_PORT}/api/v2/alerts?inhibited=true"`) to observe `PhoenixCheckoutFastBurn` active and `PhoenixCheckoutSlowBurn` suppressed. Check `curl -sS "http://127.0.0.1:${SINK_PORT}/alerts"` to verify webhook delivery, then reset with `curl -sS -X POST "http://127.0.0.1:${APP_PORT}/admin/error-rate?rate=0"`.
2. **Inject a latency spike and inspect p95 histogram alert + Kubernetes Events:**
   Run `curl -sS -X POST "http://127.0.0.1:${APP_PORT}/admin/latency?ms=300"`, send 20 requests to `/checkout`, query `phoenix:http_request_duration_seconds:p95_5m` in Prometheus (`http://127.0.0.1:${PROM_PORT}/api/v1/query?query=phoenix:http_request_duration_seconds:p95_5m`), and confirm `PhoenixCheckoutHighLatency` fires. Also inspect `kubectl --kubeconfig .state/slo-and-alerts/kubeconfig -n observability get events --sort-by=.lastTimestamp` to compare cluster Events with application logs/metrics. Reset latency with `ms=0` afterward.

## Explain It

Record concise written answers in `work/slo-and-alerts/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why burn-rate alerts?** Why do multi-window burn-rate alerts outperform static error-count or CPU threshold alerts for customer-facing services like `phoenix-checkout`?
2. **Recording rules:** Why compute `phoenix:http_errors:ratio_rate5m` in a recording rule instead of duplicating raw `rate()` queries across every alert and Grafana panel?
3. **Histogram pitfalls:** Why can you never average pre-computed p95 values across pods, and why must you always `sum by (le)` over `_bucket` counters before calling `histogram_quantile`?
4. **Pull vs push:** When does Prometheus pull scraping shine, and when do you need push-based ingestion (OTLP receiver, short-lived batch jobs)?
5. **Four signals in an incident:** During a 03:00 checkout outage, in what order do you inspect metrics, Kubernetes Events, traces, and structured logs to isolate root cause fastest?

### Predict, Try, Explain (`pca`, `otca`, `cnpa`, `cnpe`)

Work through all three prompts against your live stack before reading any reference notes (reference explanations and official Prometheus/Alertmanager/OpenTelemetry documentation links live in `labs/slo-and-alerts/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Multi-window burn-rate reset (`pca/observability/slos-slas-slis`, `pca/alerting-dashboarding/configuring-alerting-rules`):**
   - *Predict:* Why does `PhoenixCheckoutFastBurn` require BOTH `ratio_rate1m > 14.4 * 0.001` AND `ratio_rate5m > 14.4 * 0.001`? What changes when the outage ends if you only checked `ratio_rate5m`?
   - *Try:* Execute Break It step 1, reset `error-rate=0`, send healthy traffic, and compare how fast `ratio_rate1m` drops versus `ratio_rate5m`.
   - *Explain:* How does pairing a short window with a long window balance detection speed, false-positive suppression, and fast alert resolution?

2. **Alertmanager inhibition (`pca/alerting-dashboarding/alertmanager`):**
   - *Predict:* During a 50% 5xx outage, both `PhoenixCheckoutFastBurn` and `PhoenixCheckoutSlowBurn` exceed their thresholds. Which receiver gets called in `wren-alert-sink`, and what state does `PhoenixCheckoutSlowBurn` show in Alertmanager?
   - *Try:* Inspect `http://127.0.0.1:${AM_PORT}/api/v2/alerts?inhibited=true` during Break It step 1.
   - *Explain:* How do Alertmanager `inhibit_rules`, `group_by`, and `group_wait` prevent alert storms during a cascading failure?

3. **W3C Trace Context and log correlation (`otca/api-sdk/context-propagation`, `cnpa/observability-security/observability-fundamentals`):**
   - *Predict:* When a client sends `traceparent: 00-<trace-id>-<parent-span-id>-01` to `phoenix-checkout`, which fields stay identical in the response header and JSON log, and which field changes?
   - *Try:* Run `curl -i -H "traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" "http://127.0.0.1:${APP_PORT}/checkout"` and grep `4bf92f3577b34da6a3ce929d0e0e4736` in `kubectl --kubeconfig .state/slo-and-alerts/kubeconfig -n observability logs deploy/phoenix-checkout`.
   - *Explain:* Why should `trace_id` live in structured logs and trace spans rather than as a Prometheus metric label?
