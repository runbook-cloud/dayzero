# Lab 7 Notes: SLOs, Burn-Rate Alerts, Logs, Traces, and Events (`slo-and-alerts`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/slo-and-alerts/README.md`.

## Context

- Why does Ledger alert on multi-window SLO error-budget burn rates instead of static CPU or single-window error thresholds?
- How do metrics, structured logs, W3C trace context (`traceparent`), and Kubernetes Events complement each other during an incident?

## Decision

- How did you structure your Prometheus scrape config, SLI/SLO recording rules, fast-burn and slow-burn alert rules, Alertmanager routing and inhibition rules, and Grafana SLO dashboard?
- Why did you choose your recording-rule naming convention (`level:metric:operations`) and `for:` pending durations?

## Options rejected

- What alternative designs did you consider (for example alerting directly on raw `rate()` without recording rules, single-window error alerts without a short+long window pair, or paging on both fast-burn and slow-burn without inhibition) and why did you reject them?

## Failure modes

- What happens when `phoenix-checkout` returns 50% 5xx errors for 20 seconds, and then recovers?
- What happens if Prometheus cannot reach Alertmanager, or if a scrape target drops down?
- What happens if high-cardinality labels (like `trace_id` or `user_id`) are added to `phoenix_http_requests_total`?

## What I would change at 10x scale

- How does Ledger scale this stack across 50 services and multiple regions (federation / Thanos / Mimir, OpenTelemetry Collector pipelines in Lab 20, exemplars linking Prometheus histograms to Jaeger traces, Alertmanager HA gossip mesh)?
- How would you test and roll out changes to SLO alert rules safely without paging on-call engineers unnecessarily?
