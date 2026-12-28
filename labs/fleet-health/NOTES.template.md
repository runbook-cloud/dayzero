# Lab 1 Notes: Fleet Health (`wren-health`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/fleet-health/README.md`.

## Context

- What operational problem is `wren-health` solving for Ledger's platform team?
- What assumptions did you make about cluster count, network latency, and API server failure modes?

## Decision

- How did you structure concurrency, per-cluster timeouts, cancellation, and Prometheus instrumentation?
- Why did you pick that client and transport lifecycle for both one-shot mode and `--serve` mode?

## Options rejected

- What alternative designs did you consider (for example unbounded goroutines, sequential checks, shared global Prometheus registry, or per-cycle unclosed HTTP transports) and why did you reject them?

## Failure modes

- What happens when one cluster accepts a TCP connection and never replies?
- What happens when `wren-health` receives `SIGINT` or `SIGTERM` mid-check or in `--serve` mode?
- What happens when a kubeconfig context is unreachable, has an invalid TLS certificate, or returns HTTP 500 on `/readyz`?

## What I would change at 10x scale

- What breaks when Ledger grows from 3 clusters to 1,000 clusters (kubeconfig size, file descriptors, DNS/TLS handshakes, Prometheus scrape time, label cardinality, credential refresh)?
- How would you roll out changes to `wren-health` safely and roll back if a release misbehaves?
