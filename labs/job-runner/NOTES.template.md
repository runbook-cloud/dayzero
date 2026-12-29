# Lab 15 Notes: Build a Concurrent Bounded Job Runner and Profile It with pprof

## Context

- Goal: build `wren-jobs`, a bounded concurrent Go job runner with fixed worker concurrency, queue backpressure (`429`), per-attempt timeouts, retries with backoff, dead-letter recording, live `pprof` profiling, and graceful drain on `SIGINT`/`SIGTERM`.
- Concurrency and backpressure requirements:

## Decision

- Worker pool, buffered channel sizing, non-blocking enqueue (`429`), and CAS-tracked `peak_in_flight`:
- Shutdown ordering (reject new requests -> stop HTTP listener -> close queue -> `wg.Wait()`):

## Options rejected

- Spawning an unbounded goroutine per incoming `POST /jobs` request:
- Blocking HTTP handlers indefinitely when the job queue is full instead of returning `429 Too Many Requests`:

## Failure modes

- Break It #1 (bursting 50 concurrent jobs against `--workers 2 --queue-size 2` and verifying `429` backpressure + bounded `peak_in_flight` + flat goroutine count in `/debug/pprof/goroutine`):
- Break It #2 (sending `SIGTERM` while jobs are queued/running and verifying zero dropped accepted jobs and clean exit 0):

## What I would change at 10x scale

- Scaling beyond a single process (durable queue such as PostgreSQL `SKIP LOCKED` / NATS JetStream / Kafka, idempotency keys, visibility timeouts/leases for crashed workers, per-tenant fair-share queues, and continuous profiling with Pyroscope):
