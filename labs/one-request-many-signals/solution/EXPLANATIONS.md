# Lab 20 Reference Explanations: Build End-to-End OpenTelemetry SDK and Collector Pipelines (OTCA)

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/one-request-many-signals/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. Collector pipeline ordering and `memory_limiter` (`otca/collector/configuration`, `otca/collector/pipelines`, `otca/collector/transforming-data`)

- **Why `memory_limiter` must be the FIRST processor in every pipeline:**
  The `memory_limiter` processor monitors collector heap usage and applies backpressure (refusing new batches from receivers) before memory hits `limit_mib`. If `batch` is placed ahead of `memory_limiter`, incoming spikes buffer inside `batch` before `memory_limiter` ever sees them, risking OOM kills under traffic bursts.
- **Centralizing resource enrichment and PII redaction in the Collector:**
  Adding `deployment.environment.name` via `resource/env` and redacting `customer.email` via `attributes/redact_pii` in the Collector guarantees uniform compliance across polyglot services without redeploying every application binary.
- **Official references:**
  - OpenTelemetry Collector Configuration: https://opentelemetry.io/docs/collector/configuration/
  - OpenTelemetry Collector Scaling & Memory Limiter: https://opentelemetry.io/docs/collector/scaling/

### 2. W3C `traceparent` context propagation and signal correlation (`otca/api-sdk/context-propagation`, `otca/fundamentals/semantic-conventions`)

- **How `traceparent` links spans and logs across services:**
  `phoenix-api` generates a 16-byte `traceId` and 8-byte `spanId`, sends `traceparent: 00-<traceId>-<spanId>-01` over HTTP to `phoenix-payments`, and attaches the same `traceId` + `spanId` to its structured OTLP log record. `phoenix-payments` parses `traceparent`, sets `parentSpanId` to `phoenix-api`'s `spanId`, and reuses `traceId`. In any observability backend, filtering by that single `traceId` reconstructs the full distributed trace alongside its correlated logs.
- **Semantic conventions (`deployment.environment.name`, `service.name`, `http.request.method`, `url.path`):**
  Using standard OpenTelemetry Semantic Conventions ensures dashboards, alerts, and trace-to-metric links work out of the box across vendors and languages.
- **Official references:**
  - W3C Trace Context: https://www.w3.org/TR/trace-context/
  - OpenTelemetry Semantic Conventions: https://opentelemetry.io/docs/specs/semconv/
