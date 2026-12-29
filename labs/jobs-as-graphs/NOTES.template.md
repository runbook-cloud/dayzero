# Lab 21 Notes: Build Event-Driven DAG Pipelines with Argo Workflows and Events (CAPA)

## Context

- Goal: author a reusable Argo Workflows `WorkflowTemplate` DAG with `withParam` fan-out, `retryStrategy`, and output parameter aggregation, wired to an Argo Events `EventBus` (JetStream), webhook `EventSource`, and `Sensor` that injects HTTP payload parameters into triggered `Workflow`s.
- Workflow and event-driven architecture:

## Decision

- DAG dependency graph (`fanout-shards` -> `process-shard` with `withParam` -> `aggregate`) and `WorkflowTaskResult` RBAC:
- Argo Events `EventBus` (`jetstream`, `replicas: 1`) + `EventSource` + `Sensor` parameter parameterization:

## Options rejected

- Chaining linear `steps` instead of a `dag` with `dependencies` and `withParam`:
- Using deprecated `spec.nats` instead of `spec.jetstream` on `EventBus`:

## Failure modes

- Break It #1 (triggering the webhook with a custom `batch_id` and tracing the event from `EventSource` -> `EventBus` -> `Sensor` -> `Workflow`):
- Break It #2 (removing `workflowtaskresults` RBAC or breaking `withParam` JSON output and observing how Argo Workflows reports the failure):
- Predict, Try, Explain (`capa`, `cnpe`) observations:

## What I would change at 10x scale

- Scaling Argo Workflows + Events across 10,000 workflows/day (PostgreSQL workflow archive + `ttlStrategy` GC, S3/GCS artifact repository for large payloads, 3-replica JetStream EventBus, `Synchronization` semaphores/mutexes to bound concurrency, and `ClusterWorkflowTemplate` libraries):
