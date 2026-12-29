# Lab 16: Write a Reverse Proxy with Rate Limiting, Retries, and Circuit Breaking (`edge-proxy`)

## Situation

Ledger's `phoenix-payments` API sits behind an edge proxy (`wren-edge`). Without per-client rate limiting, one noisy integration exhausts backend capacity; without idempotent-only retries, transient `503` blips leak to callers while blind `POST` retries risk duplicate charges; without a circuit breaker, a failing upstream gets hammered by retry storms instead of recovering.

Your task is to implement `wren-edge` in pure Go (`work/edge-proxy/`) with per-client token-bucket rate limiting, per-attempt upstream timeouts, idempotent-only retries (`GET`/`HEAD`, never `POST`), a three-state circuit breaker (`closed`/`open`/`half_open`), and graceful `SIGINT`/`SIGTERM` shutdown.

**Environment:**
- `make up LAB=edge-proxy` prepares `.state/edge-proxy/logs/` (pure Go stdlib, zero containers or VMs required).
- **Measured memory:** `~26 MiB` peak memory footprint (`~197 MiB` peak RSS during `go test -race ./...`), measured via `/usr/bin/time -l` on Apple Silicon macOS (pure Go stdlib, zero containers or VMs; fits well within the 1 GiB budget).

## Build

Implement `wren-edge` in `work/edge-proxy/` (`main.go` and unit tests) supporting:

1. **CLI flags:**
   - `--addr` (default `127.0.0.1:8080`), `--upstream` (required upstream base URL), `--attempt-timeout` (default `150ms`), `--max-retries` (default `2`), `--rate-rps` (default `10`), `--rate-burst` (default `5`), `--cb-threshold` (default `3`), `--cb-open-duration` (default `300ms`).
2. **HTTP endpoints:**
   - `GET /healthz`: `200 OK` (`ok\n`).
   - `GET /status`: JSON `{"circuit_state", "consecutive_failures", "upstream_calls", "rate_limited", "circuit_rejected", "retried"}`.
   - All other paths (`/`):
     - Per-client token-bucket rate limiter keyed by `X-Client-ID` (fallback: remote IP). Returns `429 Too Many Requests` with `Retry-After: 1` when exhausted.
     - Three-state circuit breaker (`closed`, `open`, `half_open` with single-probe guard). Fast-fails with `503 Service Unavailable` and `X-Circuit-State: open` without hitting upstream while open.
     - Per-attempt timeout (`--attempt-timeout`) and retries (`--max-retries`) ONLY for idempotent methods (`GET`, `HEAD`) on `502`/`503`/`504`/transport errors; NEVER retry `POST`.
3. **Graceful shutdown:**
   - Handle `SIGINT`/`SIGTERM` via `http.Server.Shutdown` and exit `0`.

## Acceptance Criteria

Running `make check LAB=edge-proxy` executes `labs/edge-proxy/acceptance/` and verifies:

1. `Test01_BuildAndRaceUnitTests`: `go build -race` and `go test -race ./...` pass in `work/edge-proxy/`.
2. `Test02_ForwardingAndIdempotentRetries`: `GET` retries transient `503`s and recovers with `200`; `POST` is NEVER retried (strictly 1 upstream attempt).
3. `Test03_TokenBucketRateLimiting`: `client-a` exceeds burst and receives `429` with `Retry-After` (upstream untouched), while `client-b` succeeds immediately.
4. `Test04_CircuitBreakerTripOpenAndHalfOpenRecovery`: 3 failures trip `open` (next request fast-fails with `503` and 0 upstream calls); after `--cb-open-duration`, a healthy `half_open` probe restores `closed`.
5. `Test05_GracefulShutdown`: `SIGTERM` exits `0` cleanly.

## Milestones

### Milestone 1: Reverse Proxy, Timeouts, and Idempotent Retries (120-180 min)
- Run `make up LAB=edge-proxy`, implement request forwarding, per-attempt context timeouts, and `GET`/`HEAD`-only retries in `work/edge-proxy/main.go`.

### Milestone 2: Per-Client Token Bucket, Circuit Breaker, and Shutdown (120-180 min)
- Add per-client token-bucket rate limiting, the three-state circuit breaker, `/status`, unit tests (`go test -race ./...`), and graceful `SIGTERM` shutdown.
- Verify the full suite with `make check LAB=edge-proxy`.

## Break It

After all acceptance tests pass, run these two scenarios against `wren-edge` and record what you observe in `work/edge-proxy/NOTES.md`:

1. **Trip the circuit breaker against a dead upstream:**
   Point `wren-edge --cb-threshold 3 --cb-open-duration 5s` at an unused local port, fire 4 `GET` requests, and inspect `GET /status` to confirm `circuit_state: "open"` and `circuit_rejected: 1` (the 4th request never dialed the upstream).
2. **Verify `POST` is never retried:**
   Point `wren-edge --max-retries 2` at an upstream returning `503`, send `POST /orders`, and confirm `retried` in `GET /status` stays `0` while `upstream_calls` increments by strictly `1`.

## Explain It

Record concise written answers in `work/edge-proxy/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Idempotency and retries:** Why is retrying `POST /orders` on a network timeout dangerous without an application-level idempotency key?
2. **Retry storms:** How does a naive 3-retry policy across a 3-tier microservice chain amplify a transient outage into a 27x traffic storm?
3. **Circuit breaker half-open guard:** Why must `half_open` allow only a single probe (or bounded concurrency) instead of immediately letting all waiting traffic through?
4. **Rate-limiting keys:** What happens to shared NAT/corporate-proxy clients if you rate-limit strictly by IP vs by authenticated `X-Client-ID`?
5. **What breaks at 10x scale?** Across 20 edge proxy replicas, how do you enforce global per-tenant rate limits without adding a synchronous Redis round-trip to every hot-path request?

### Predict, Try, Explain (`ica`)

Work through both prompts against `wren-edge` before reading any reference notes (reference explanations live in `labs/edge-proxy/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Idempotent retries and retry budgets (`ica/traffic-management/resilience-features`):**
   - *Predict:* If an upstream returns `503` on every request and `--max-retries 2` is configured, how many upstream calls does `GET /items` make vs `POST /orders`?
   - *Try:* Run Break It step 2 and inspect `GET /status`.
   - *Explain:* How does this map to Istio `VirtualService` `retries` (`retryOn: 5xx,reset,connect-failure`) and why do service meshes also cap retries with retry budgets?

2. **Circuit breaker states and outlier detection (`ica/traffic-management/resilience-features`):**
   - *Predict:* While `circuit_state` is `open`, what HTTP status code does the caller receive, and does the upstream see the request?
   - *Try:* Run Break It step 1 and inspect `GET /status` before and after `--cb-open-duration` elapses.
   - *Explain:* How does `wren-edge`'s circuit breaker compare to Envoy/Istio `DestinationRule` `outlierDetection` (`consecutive5xxErrors`, `baseEjectionTime`)?
