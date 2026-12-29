# Lab 15: Build a Concurrent Bounded Job Runner and Profile It with pprof (`job-runner`)

## Situation

Ledger's background billing workers (`wren-jobs`) recently OOM-killed under a flash-sale burst because every incoming HTTP request spawned an unbounded goroutine. Your task is to build a race-clean, pure-Go bounded job runner (`work/job-runner/`) with fixed worker concurrency, non-blocking queue backpressure (`429 Too Many Requests`), per-attempt timeouts, retries with linear backoff, dead-letter recording, live `pprof` profiling endpoints, and graceful drain on `SIGINT`/`SIGTERM`.

**Environment:**
- `make up LAB=job-runner` prepares `.state/job-runner/profiles/` for local `pprof` captures (pure Go stdlib, zero containers or VMs required).
- **Measured memory:** `~25 MiB` peak memory footprint (`~204 MiB` peak RSS during `go test -race ./...`), measured via `/usr/bin/time -l` on Apple Silicon macOS (pure Go stdlib, zero containers or VMs; fits well within the 1 GiB budget).

## Build

Implement `wren-jobs` in `work/job-runner/` (`main.go` and unit tests) supporting:

1. **CLI flags:**
   - `--addr` (default `127.0.0.1:8080`), `--workers` (default `4`), `--queue-size` (default `8`), `--job-timeout` (default `200ms`), `--max-retries` (default `2`), `--backoff` (default `20ms`).
2. **HTTP API (on a dedicated `http.ServeMux`):**
   - `GET /healthz`: `200 OK` (`ok\n`).
   - `POST /jobs`: accepts `{"id": "...", "duration_ms": 50, "fail_attempts": 0}`, returns `202 Accepted` on enqueue, `429 Too Many Requests` when the bounded queue is full, or `503 Service Unavailable` when draining.
   - `GET /jobs/{id}`: returns `{"id", "status", "attempts", "error"}` (`queued` | `running` | `succeeded` | `dead_letter`).
   - `GET /stats`: returns `{"workers", "queue_size", "in_flight", "peak_in_flight", "queued", "succeeded", "dead_letter", "rejected", "goroutines"}`.
   - `GET /dead-letters`: returns JSON array of dead-lettered jobs.
   - `GET /debug/pprof/`, `/debug/pprof/goroutine`, `/debug/pprof/heap`, `/debug/pprof/profile`, `/debug/pprof/trace`.
3. **Execution and graceful shutdown:**
   - Strictly cap concurrent job execution at `--workers` (`peak_in_flight <= workers`).
   - Enforce `--job-timeout` per attempt; retry up to `--max-retries` times with backoff; move exhausted jobs to `/dead-letters`.
   - On `SIGINT`/`SIGTERM`, stop accepting new jobs (`503`), shut down the HTTP listener, close the queue safely without races, drain all accepted jobs, and exit `0`.

## Acceptance Criteria

Running `make check LAB=job-runner` executes `labs/job-runner/acceptance/` and verifies:

1. `Test01_BuildAndRaceUnitTests`: `go build -race` and `go test -race ./...` pass in `work/job-runner/`.
2. `Test02_BoundedConcurrencyAndBackpressure`: bursting 20 concurrent jobs against `--workers 2 --queue-size 2` triggers `429` backpressure, caps `peak_in_flight <= 2`, and completes all accepted (`202`) jobs.
3. `Test03_TimeoutRetriesAndDeadLetter`: transient failures succeed on retry (`attempts == 2`), while jobs exceeding `--job-timeout` across all retries land in `/dead-letters` (`status == "dead_letter"`).
4. `Test04_PprofAndGracefulShutdownDrain`: `/debug/pprof/goroutine` and `/debug/pprof/heap` return `200 OK`, and sending `SIGTERM` while jobs are queued/running drains cleanly with exit code `0`.

## Milestones

### Milestone 1: Bounded Worker Pool, Backpressure, and Retries (120-180 min)
- Run `make up LAB=job-runner`, implement the fixed worker pool, non-blocking `429` enqueue, per-attempt timeout, retries, and dead-letter store in `work/job-runner/main.go`.
- Write race-clean unit tests (`go test -race ./...`).

### Milestone 2: Live pprof Profiling and Graceful Drain (90-150 min)
- Wire `net/http/pprof` onto the dedicated `ServeMux` and implement race-free `SIGINT`/`SIGTERM` draining.
- Verify the full suite with `make check LAB=job-runner`.

## Break It

After all acceptance tests pass, run these two scenarios against a running `wren-jobs` instance and record what you observe in `work/job-runner/NOTES.md`:

1. **Burst load + live goroutine profile:**
   Start `wren-jobs --addr 127.0.0.1:18080 --workers 2 --queue-size 2`, burst 30 concurrent `POST /jobs` requests (`duration_ms: 100`), capture `curl -s 'http://127.0.0.1:18080/debug/pprof/goroutine?debug=1'` and `curl -s http://127.0.0.1:18080/stats`, and confirm `peak_in_flight <= 2`, `rejected > 0`, and goroutine count returns to baseline after the burst.
2. **SIGTERM during active queue drain:**
   Submit 6 jobs (`duration_ms: 150`) and immediately send `kill -TERM <pid>`, confirming the server stops accepting new requests, drains in-flight work cleanly, and exits `0`.

## Explain It

Record concise written answers in `work/job-runner/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Backpressure vs unbounded queues:** Why is returning `429 Too Many Requests` immediately safer than letting an unbounded slice or goroutine count absorb a traffic spike?
2. **Race-free channel closure:** Why is closing the job channel from the shutdown goroutine unsafe if HTTP handlers can still call `queue <- job`, and how does an `RWMutex` prevent a send-on-closed-channel panic?
3. **Timeouts and retry storms:** Why should retry backoff include jitter in production, and how can retries amplify an outage if a downstream service is overloaded?
4. **Reading `pprof` profiles:** How do `/debug/pprof/goroutine?debug=1` and `/debug/pprof/heap` help distinguish a goroutine leak from a live memory cache growth?
5. **What breaks at 10x scale?** When moving from a single-process in-memory queue to 50 worker replicas handling 10,000 jobs/sec, how do you preserve at-least-once delivery, idempotency, visibility timeouts, and fair tenant scheduling?
