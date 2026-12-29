# Lab 16 Notes: Write a Reverse Proxy with Rate Limiting, Retries, and Circuit Breaking

## Context

- Goal: build `wren-edge`, a pure-Go reverse proxy with per-client token-bucket rate limiting (`429` + `Retry-After`), per-attempt timeouts, idempotent-only retries (`GET`/`HEAD`, never `POST`), a three-state circuit breaker (`closed`/`open`/`half_open`), and clean `SIGINT`/`SIGTERM` shutdown.
- Resilience requirements and failure boundaries:

## Decision

- Per-client token bucket vs global rate limiting, and `X-Client-ID` / client IP keying:
- Circuit breaker state machine (`closed` -> `open` -> `half_open` -> `closed`) and single-probe guard:

## Options rejected

- Retrying non-idempotent `POST` requests without idempotency keys:
- Unlimited retries without a circuit breaker or retry budget:

## Failure modes

- Break It #1 (tripping the circuit breaker against a failing upstream and confirming upstream receives zero requests while `open`):
- Break It #2 (sending a `POST` request to a failing upstream and confirming strictly 1 upstream attempt):
- Predict, Try, Explain (`ica/traffic-management/resilience-features`) observations:

## What I would change at 10x scale

- Scaling edge resilience across a fleet of proxies (distributed rate-limit state with local token-bucket fallback, adaptive concurrency limits, percentage-based retry budgets <= 10-20%, Envoy/Istio `DestinationRule` outlier detection, and Prometheus metrics per upstream):
