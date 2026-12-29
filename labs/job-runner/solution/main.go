package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type JobRequest struct {
	ID           string `json:"id"`
	DurationMS   int    `json:"duration_ms"`
	FailAttempts int    `json:"fail_attempts"`
}

type JobStatus struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
	Error    string `json:"error,omitempty"`
}

type Stats struct {
	Workers      int   `json:"workers"`
	QueueSize    int   `json:"queue_size"`
	InFlight     int64 `json:"in_flight"`
	PeakInFlight int64 `json:"peak_in_flight"`
	Queued       int   `json:"queued"`
	Succeeded    int64 `json:"succeeded"`
	DeadLetter   int64 `json:"dead_letter"`
	Rejected     int64 `json:"rejected"`
	Goroutines   int   `json:"goroutines"`
}

type Runner struct {
	workers    int
	queueSize  int
	jobTimeout time.Duration
	maxRetries int
	backoff    time.Duration

	enqueueMu sync.RWMutex
	draining  bool
	queue     chan JobRequest
	wg        sync.WaitGroup

	mu          sync.RWMutex
	jobs        map[string]*JobStatus
	deadLetters []JobStatus

	inFlight     atomic.Int64
	peakInFlight atomic.Int64
	succeeded    atomic.Int64
	deadLetter   atomic.Int64
	rejected     atomic.Int64
}

func NewRunner(workers, queueSize int, jobTimeout time.Duration, maxRetries int, backoff time.Duration) *Runner {
	r := &Runner{
		workers:    workers,
		queueSize:  queueSize,
		jobTimeout: jobTimeout,
		maxRetries: maxRetries,
		backoff:    backoff,
		queue:      make(chan JobRequest, queueSize),
		jobs:       make(map[string]*JobStatus),
	}
	for range workers {
		r.wg.Add(1)
		go r.worker()
	}
	return r
}

func (r *Runner) recordPeak(cur int64) {
	for {
		prev := r.peakInFlight.Load()
		if cur <= prev {
			return
		}
		if r.peakInFlight.CompareAndSwap(prev, cur) {
			return
		}
	}
}

func (r *Runner) worker() {
	defer r.wg.Done()
	for job := range r.queue {
		r.execute(job)
	}
}

func (r *Runner) execute(job JobRequest) {
	cur := r.inFlight.Add(1)
	r.recordPeak(cur)
	defer r.inFlight.Add(-1)

	r.mu.Lock()
	if st, ok := r.jobs[job.ID]; ok {
		st.Status = "running"
	}
	r.mu.Unlock()

	var lastErr error
	attempts := 0
	for attempt := 1; attempt <= 1+r.maxRetries; attempt++ {
		attempts = attempt
		err := r.runAttempt(job, attempt)
		if err == nil {
			r.mu.Lock()
			if st, ok := r.jobs[job.ID]; ok {
				st.Status = "succeeded"
				st.Attempts = attempts
				st.Error = ""
			}
			r.mu.Unlock()
			r.succeeded.Add(1)
			return
		}
		lastErr = err
		if attempt <= r.maxRetries && r.backoff > 0 {
			time.Sleep(r.backoff * time.Duration(attempt))
		}
	}

	errMsg := ""
	if lastErr != nil {
		errMsg = lastErr.Error()
	}
	dl := JobStatus{
		ID:       job.ID,
		Status:   "dead_letter",
		Attempts: attempts,
		Error:    errMsg,
	}
	r.mu.Lock()
	r.jobs[job.ID] = &dl
	r.deadLetters = append(r.deadLetters, dl)
	r.mu.Unlock()
	r.deadLetter.Add(1)
}

func (r *Runner) runAttempt(job JobRequest, attempt int) error {
	ctx, cancel := context.WithTimeout(context.Background(), r.jobTimeout)
	defer cancel()

	dur := time.Duration(job.DurationMS) * time.Millisecond
	if dur > 0 {
		timer := time.NewTimer(dur)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return errors.New("job attempt timed out")
		case <-timer.C:
		}
	}
	if attempt <= job.FailAttempts {
		return fmt.Errorf("simulated failure on attempt %d", attempt)
	}
	return nil
}

func (r *Runner) Enqueue(job JobRequest) (int, error) {
	if job.ID == "" {
		return http.StatusBadRequest, errors.New("job id is required")
	}
	r.enqueueMu.RLock()
	defer r.enqueueMu.RUnlock()

	if r.draining {
		r.rejected.Add(1)
		return http.StatusServiceUnavailable, errors.New("runner is draining")
	}

	r.mu.Lock()
	r.jobs[job.ID] = &JobStatus{ID: job.ID, Status: "queued"}
	r.mu.Unlock()

	select {
	case r.queue <- job:
		return http.StatusAccepted, nil
	default:
		r.mu.Lock()
		delete(r.jobs, job.ID)
		r.mu.Unlock()
		r.rejected.Add(1)
		return http.StatusTooManyRequests, errors.New("job queue full")
	}
}

func (r *Runner) Drain() {
	r.enqueueMu.Lock()
	if !r.draining {
		r.draining = true
		close(r.queue)
	}
	r.enqueueMu.Unlock()
	r.wg.Wait()
}

func (r *Runner) Stats() Stats {
	return Stats{
		Workers:      r.workers,
		QueueSize:    r.queueSize,
		InFlight:     r.inFlight.Load(),
		PeakInFlight: r.peakInFlight.Load(),
		Queued:       len(r.queue),
		Succeeded:    r.succeeded.Load(),
		DeadLetter:   r.deadLetter.Load(),
		Rejected:     r.rejected.Load(),
		Goroutines:   runtime.NumGoroutine(),
	}
}

func (r *Runner) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("POST /jobs", func(w http.ResponseWriter, req *http.Request) {
		var jr JobRequest
		if err := json.NewDecoder(req.Body).Decode(&jr); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		code, err := r.Enqueue(jr)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": jr.ID, "status": "queued"})
	})
	mux.HandleFunc("GET /jobs/{id}", func(w http.ResponseWriter, req *http.Request) {
		id := req.PathValue("id")
		r.mu.RLock()
		st, ok := r.jobs[id]
		var copySt JobStatus
		if ok {
			copySt = *st
		}
		r.mu.RUnlock()
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(copySt)
	})
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(r.Stats())
	})
	mux.HandleFunc("GET /dead-letters", func(w http.ResponseWriter, _ *http.Request) {
		r.mu.RLock()
		out := append([]JobStatus(nil), r.deadLetters...)
		r.mu.RUnlock()
		if out == nil {
			out = []JobStatus{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})

	// Explicit pprof endpoints on the dedicated mux.
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	workers := flag.Int("workers", 4, "fixed worker concurrency")
	queueSize := flag.Int("queue-size", 8, "bounded job queue size")
	jobTimeout := flag.Duration("job-timeout", 200*time.Millisecond, "per-attempt job timeout")
	maxRetries := flag.Int("max-retries", 2, "maximum retry attempts after initial try")
	backoff := flag.Duration("backoff", 20*time.Millisecond, "base retry backoff duration")
	flag.Parse()

	if *workers < 1 || *queueSize < 1 {
		fmt.Fprintln(os.Stderr, "wren-jobs: --workers and --queue-size must be >= 1")
		os.Exit(2)
	}

	runner := NewRunner(*workers, *queueSize, *jobTimeout, *maxRetries, *backoff)
	srv := &http.Server{
		Addr:              *addr,
		Handler:           runner.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wren-jobs: listen %s: %v\n", *addr, err)
		os.Exit(1)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case sig := <-sigCh:
		fmt.Fprintf(os.Stderr, "wren-jobs: received %s, draining...\n", sig)
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
		runner.Drain()
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "wren-jobs: serve error: %v\n", err)
			os.Exit(1)
		}
	}
}
