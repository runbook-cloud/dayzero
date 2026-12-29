# Lab 16 Reference Explanations: Write a Reverse Proxy with Rate Limiting, Retries, and Circuit Breaking

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/edge-proxy/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. Idempotent retries and retry storms (`ica/traffic-management/resilience-features`)

- **Why `GET`/`HEAD` may be retried while `POST` must not:**
  HTTP `GET` and `HEAD` are safe and idempotent: repeating a timed-out `GET /items` cannot double-charge a customer. A timed-out `POST /orders` might have already committed on the upstream before the response dropped; retrying it blindly creates duplicate orders unless the application enforces explicit idempotency keys.
- **Preventing retry storms:**
  If every client retries 3x against an already overloaded upstream, traffic multiplies by 4x and deepens the outage. Combining a circuit breaker (which fast-fails once consecutive failures cross `--cb-threshold`) with per-client rate limiting and bounded retry budgets prevents cascading collapse.
- **Official references:**
  - Istio Traffic Management (Timeouts, Retries, Circuit Breaking): https://istio.io/latest/docs/concepts/traffic-management/#network-resilience-and-testing

### 2. Circuit breaker states and token-bucket rate limiting (`ica/traffic-management/resilience-features`)

- **Closed -> Open -> Half-Open -> Closed:**
  In `closed`, requests flow normally while consecutive failures are counted. Crossing `--cb-threshold` trips `open`, returning `503` immediately without touching the upstream so it has headroom to recover. After `--cb-open-duration`, `half_open` admits a single probe request; if it succeeds, the circuit closes; if it fails, it re-opens immediately.
- **Why per-client token buckets beat a single global counter:**
  A single global limiter lets one noisy tenant exhaust quota for all healthy tenants. Keying token buckets by `X-Client-ID` (or client IP) isolates noisy neighbors and signals backpressure with `429 Too Many Requests` + `Retry-After`.
