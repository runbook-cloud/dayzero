# Lab 20: Build End-to-End OpenTelemetry SDK and Collector Pipelines (OTCA) (`one-request-many-signals`)

## Situation

Ledger's `phoenix-api` calls `phoenix-payments` on every `/checkout` request, propagating W3C `traceparent` headers and emitting OTLP traces, metrics, and correlated structured logs to an OpenTelemetry Collector (`v0.167.0`). Currently the Collector only logs traces to `debug`, lacks `health_check`, drops metrics and logs, adds no environment resource attributes, and leaks raw `customer.email` PII.

Your task is to author the complete OpenTelemetry Collector configuration (`work/one-request-many-signals/config/collector.yaml`) with `health_check`, `memory_limiter` first in every pipeline, `resource` enrichment, PII redaction, `batch`, and `otlphttp` export to `wren-otlp-sink` across all three signals (traces, metrics, logs).

**Environment:**
- `make up LAB=one-request-many-signals` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running OpenTelemetry Collector Contrib `v0.167.0` and `wren-otlp-sink` in `observability`, plus `phoenix-api` -> `phoenix-payments` in `phoenix`. All images are pinned to verified multi-arch digests and `~/.kube/config` is untouched.
- **Measured memory:** `~677 MiB` peak (`667.4 MiB` baseline after provisioning, `677.4 MiB` after OTLP traces, metrics, and logs export and acceptance tests), measured via `docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'` on the `kind` control-plane container on Apple Silicon macOS with Colima (fits comfortably within the 5 GiB budget).

## Build

Author `work/one-request-many-signals/config/collector.yaml` and apply it via `work/one-request-many-signals/apply.sh`:

1. **Extension & receiver:**
   - `extensions.health_check` listening on `0.0.0.0:13133` (enabled in `service.extensions`).
   - `receivers.otlp` with gRPC (`0.0.0.0:4317`) and HTTP (`0.0.0.0:4318`).
2. **Processors (ordered carefully):**
   - `memory_limiter` FIRST in every pipeline (`check_interval: 1s`, `limit_mib: 256`, `spike_limit_mib: 64`).
   - `resource/env`: upsert `deployment.environment.name = "production"`.
   - `attributes/redact_pii`: update `customer.email` to `"[REDACTED]"`.
   - `batch`: `timeout: 1s`, `send_batch_size: 64`.
3. **Exporter and pipelines:**
   - `exporters.otlphttp/sink`: `endpoint: http://wren-otlp-sink.observability.svc.cluster.local:4318`, `encoding: json`, `tls.insecure: true`.
   - `service.pipelines`: wire `traces`, `metrics`, and `logs` from `otlp` through the processors (`attributes/redact_pii` on `traces` and `logs`) to `otlphttp/sink`.

## Acceptance Criteria

Running `make check LAB=one-request-many-signals` executes `labs/one-request-many-signals/acceptance/` and verifies:

1. `Test01_CollectorHealthCheckAndConfigReady`: `otel-collector` `:13133/` responds `200 OK` (`Server available`).
2. `Test02_CorrelatedTracesMetricsLogsAndContextPropagation`: triggering `phoenix-api /checkout` produces a parent span (`phoenix-api`), child span (`phoenix-payments` with matching `parentSpanId`), correlated log record with the same `traceId`, `phoenix.checkout.requests` metric, and `deployment.environment.name=production` in `wren-otlp-sink`.
3. `Test03_PIIRedactedAcrossSignals`: `alice@example.com` is absent from all exported signals and replaced with `[REDACTED]`.

## Milestones

### Milestone 1: Health Check, Receivers, and Tri-Signal Pipelines (150-210 min)
- Run `make up LAB=one-request-many-signals`, author `config/collector.yaml`, and apply with `DAYZERO_KUBECONFIG=.state/one-request-many-signals/kubeconfig work/one-request-many-signals/apply.sh`.
- Trigger a traced checkout and inspect the Collector health endpoint:
  ```bash
  kubectl --kubeconfig .state/one-request-many-signals/kubeconfig get --raw /api/v1/namespaces/observability/services/otel-collector:13133/proxy/
  kubectl --kubeconfig .state/one-request-many-signals/kubeconfig get --raw /api/v1/namespaces/phoenix/services/phoenix-api:8080/proxy/checkout
  ```

### Milestone 2: Resource Enrichment, PII Redaction, and Verification (150-210 min)
- Add `resource/env` and `attributes/redact_pii` processors and inspect `wren-otlp-sink` `/dump` to confirm `traceId` correlation and PII redaction.
- Verify the full suite with `make check LAB=one-request-many-signals`.

## Break It

After all acceptance tests pass, inject these two scenarios against your cluster and record what you observe in `work/one-request-many-signals/NOTES.md`:

1. **Inspect correlated signals in `wren-otlp-sink`:**
   Run `kubectl --kubeconfig .state/one-request-many-signals/kubeconfig get --raw /api/v1/namespaces/observability/services/wren-otlp-sink:4318/proxy/dump` and confirm the same `traceId` links the `phoenix-api` parent span, `phoenix-payments` child span, and `phoenix-api` log record while `customer.email` shows `[REDACTED]`.
2. **Test removing `attributes/redact_pii`:**
   Temporarily remove `attributes/redact_pii` from the `traces` pipeline, re-apply, trigger `/checkout`, and observe raw `alice@example.com` leaking into `wren-otlp-sink` (then restore `attributes/redact_pii`).

## Explain It

Record concise written answers in `work/one-request-many-signals/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Processor ordering:** Why must `memory_limiter` precede `batch` in every OpenTelemetry Collector pipeline?
2. **W3C `traceparent`:** What are the four dash-separated fields in `00-<trace-id>-<parent-id>-01`, and what breaks if a proxy strips the `traceparent` header?
3. **Collector vs SDK redaction:** What are the pros and cons of redacting PII in the Collector (`attributes`/`transform`) vs inside each service's SDK?
4. **Agent vs Gateway topology:** When should you run the Collector as a per-node DaemonSet agent vs a central Gateway Deployment (e.g., for tail-based sampling)?
5. **What breaks at 10x scale?** At 50,000 spans/sec across 50 microservices, how do you shard Gateway collectors by `traceID` (`loadbalancingexporter`), enable persistent sending queues, and manage tail-sampling memory?

### Predict, Try, Explain (`otca`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations live in `labs/one-request-many-signals/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Collector pipeline ordering and PII redaction (`otca/collector/configuration`, `otca/collector/pipelines`, `otca/collector/transforming-data`):**
   - *Predict:* If you include `attributes/redact_pii` in the `traces` pipeline but forget to include it in the `logs` pipeline, what happens to `customer.email`?
   - *Try:* Run Break It step 1 and verify both spans and log records show `[REDACTED]`.
   - *Explain:* Why are `traces`, `metrics`, and `logs` configured as independent pipelines inside `service.pipelines`?

2. **W3C `traceparent` propagation and signal correlation (`otca/api-sdk/context-propagation`, `otca/fundamentals/semantic-conventions`):**
   - *Predict:* How does `phoenix-payments` know what `parentSpanId` to set on its `GET /charge` span?
   - *Try:* Trigger `/checkout` (Milestone 1 command) and compare the returned `span_id` against `parentSpanId` in `wren-otlp-sink` `/dump`.
   - *Explain:* How do shared `traceId` + `spanId` fields on structured logs let an on-call engineer jump straight from a slow span to the exact log lines produced during that request?
