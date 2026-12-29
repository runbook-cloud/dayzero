# Lab 15 Reference Explanations: Build a Concurrent Bounded Job Runner and Profile It with pprof

Do not read this file until you have completed the lab and recorded your own answers in `work/job-runner/NOTES.md`.

## Key Design Notes

- **Bounded concurrency + non-blocking backpressure (`429`):**
  A fixed worker pool (`--workers`) reading from a bounded buffered channel (`--queue-size`) guarantees both CPU/memory concurrency and queue depth stay strictly capped under traffic spikes. Using a non-blocking `select { case queue <- job: ... default: return 429 }` prevents slow downstream work from piling up thousands of blocked HTTP handler goroutines.
- **Race-free graceful shutdown:**
  Holding an `RWMutex` read lock during `Enqueue` and acquiring the write lock before setting `draining = true` and calling `close(queue)` guarantees that no concurrent HTTP handler can send on a closed channel while `srv.Shutdown()` finishes in-flight requests and `wg.Wait()` drains all accepted jobs cleanly.
- **Live `pprof` profiling:**
  Registering `net/http/pprof` handlers explicitly on the application's dedicated `http.ServeMux` (rather than relying on `http.DefaultServeMux`) lets operators inspect `/debug/pprof/goroutine` and `/debug/pprof/heap` safely and verify zero goroutine leaks after bursts.
