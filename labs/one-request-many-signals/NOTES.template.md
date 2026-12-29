# Lab 20 Notes: Build End-to-End OpenTelemetry SDK and Collector Pipelines (OTCA)

## Context

- Goal: configure OpenTelemetry Collector (`v0.167.0`) pipelines for traces, metrics, and logs with `health_check`, `memory_limiter` first, `resource` enrichment (`deployment.environment.name`), PII redaction (`customer.email`), and `batch` export to `wren-otlp-sink`, verifying W3C `traceparent` propagation across `phoenix-api` -> `phoenix-payments`.
- Signal correlation and Collector pipeline architecture:

## Decision

- Processor ordering (`memory_limiter` -> `resource/env` -> `attributes/redact_pii` -> `batch`) across all three signals:
- Redacting PII in the Collector (`attributes` / `transform`) vs in every application SDK:

## Options rejected

- Putting `batch` before `memory_limiter` (risks OOM before backpressure engages):
- Exporting raw unredacted PII (`customer.email`) to observability backends:

## Failure modes

- Break It #1 (removing `attributes/redact_pii` from the traces or logs pipeline and observing raw PII leak in `wren-otlp-sink`):
- Break It #2 (removing `health_check` extension and observing liveness/readiness probe failure on `:13133`):
- Predict, Try, Explain (`otca`) observations:

## What I would change at 10x scale

- Scaling OpenTelemetry pipelines across a multi-cluster fleet (DaemonSet agent collectors forwarding to load-balanced Gateway collectors for tail-based sampling, `loadbalancingexporter` routing by `traceID`, persistent sending queues, and OpenTelemetry Operator auto-instrumentation):
