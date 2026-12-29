package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type tokenBucket struct {
	tokens float64
	last   time.Time
}

type RateLimiter struct {
	rps     float64
	burst   float64
	mu      sync.Mutex
	buckets map[string]*tokenBucket
}

func NewRateLimiter(rps float64, burst int) *RateLimiter {
	return &RateLimiter{
		rps:     rps,
		burst:   float64(burst),
		buckets: make(map[string]*tokenBucket),
	}
}

func (rl *RateLimiter) Allow(key string, now time.Time) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	b, ok := rl.buckets[key]
	if !ok {
		b = &tokenBucket{tokens: rl.burst, last: now}
		rl.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * rl.rps
		if b.tokens > rl.burst {
			b.tokens = rl.burst
		}
		b.last = now
	}
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

type CircuitBreaker struct {
	threshold    int
	openDuration time.Duration

	mu               sync.Mutex
	state            string
	failures         int
	openUntil        time.Time
	halfOpenInFlight bool
}

func NewCircuitBreaker(threshold int, openDuration time.Duration) *CircuitBreaker {
	return &CircuitBreaker{
		threshold:    threshold,
		openDuration: openDuration,
		state:        "closed",
	}
}

func (cb *CircuitBreaker) Allow(now time.Time) (bool, string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case "closed":
		return true, "closed"
	case "open":
		if now.Before(cb.openUntil) {
			return false, "open"
		}
		cb.state = "half_open"
		cb.halfOpenInFlight = true
		return true, "half_open"
	case "half_open":
		if cb.halfOpenInFlight {
			return false, "half_open"
		}
		cb.halfOpenInFlight = true
		return true, "half_open"
	default:
		return true, "closed"
	}
}

func (cb *CircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures = 0
	cb.state = "closed"
	cb.halfOpenInFlight = false
}

func (cb *CircuitBreaker) RecordFailure(now time.Time) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures++
	if cb.state == "half_open" || cb.failures >= cb.threshold {
		cb.state = "open"
		cb.openUntil = now.Add(cb.openDuration)
		cb.halfOpenInFlight = false
	}
}

func (cb *CircuitBreaker) Snapshot(now time.Time) (string, int) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	st := cb.state
	if st == "open" && !now.Before(cb.openUntil) {
		st = "half_open"
	}
	return st, cb.failures
}

type Proxy struct {
	upstream       *url.URL
	client         *http.Client
	attemptTimeout time.Duration
	maxRetries     int
	limiter        *RateLimiter
	breaker        *CircuitBreaker

	upstreamCalls   atomic.Int64
	rateLimited     atomic.Int64
	circuitRejected atomic.Int64
	retried         atomic.Int64
}

func NewProxy(upstream *url.URL, attemptTimeout time.Duration, maxRetries int, limiter *RateLimiter, breaker *CircuitBreaker) *Proxy {
	return &Proxy{
		upstream: upstream,
		client: &http.Client{
			Transport: &http.Transport{
				DisableKeepAlives: true,
			},
		},
		attemptTimeout: attemptTimeout,
		maxRetries:     maxRetries,
		limiter:        limiter,
		breaker:        breaker,
	}
}

func clientKey(r *http.Request) string {
	if id := r.Header.Get("X-Client-ID"); id != "" {
		return id
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func isIdempotent(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

func isTransientStatus(code int) bool {
	return code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

func (p *Proxy) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		state, failures := p.breaker.Snapshot(time.Now())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"circuit_state":        state,
			"consecutive_failures": failures,
			"upstream_calls":       p.upstreamCalls.Load(),
			"rate_limited":         p.rateLimited.Load(),
			"circuit_rejected":     p.circuitRejected.Load(),
			"retried":              p.retried.Load(),
		})
	})
	mux.HandleFunc("/", p.serveProxy)
	return mux
}

func (p *Proxy) serveProxy(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	if !p.limiter.Allow(clientKey(r), now) {
		p.rateLimited.Add(1)
		w.Header().Set("Retry-After", "1")
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	ok, cbState := p.breaker.Allow(now)
	if !ok {
		p.circuitRejected.Add(1)
		w.Header().Set("X-Circuit-State", cbState)
		http.Error(w, "circuit breaker open", http.StatusServiceUnavailable)
		return
	}

	var bodyBytes []byte
	if r.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read request body failed", http.StatusBadRequest)
			return
		}
	}

	attempts := 1
	if isIdempotent(r.Method) {
		attempts += p.maxRetries
	}

	var lastResp *http.Response
	var lastBody []byte
	var lastErr error

	for attempt := 1; attempt <= attempts; attempt++ {
		if attempt > 1 {
			p.retried.Add(1)
			time.Sleep(10 * time.Millisecond)
		}
		resp, respBody, err := p.doUpstreamAttempt(r, bodyBytes)
		if err == nil && !isTransientStatus(resp.StatusCode) {
			p.breaker.RecordSuccess()
			copyResponse(w, resp, respBody)
			return
		}
		lastResp = resp
		lastBody = respBody
		lastErr = err
	}

	p.breaker.RecordFailure(time.Now())
	if lastResp != nil {
		copyResponse(w, lastResp, lastBody)
		return
	}
	if errors.Is(lastErr, context.DeadlineExceeded) {
		http.Error(w, "upstream timeout", http.StatusGatewayTimeout)
		return
	}
	http.Error(w, "upstream unavailable", http.StatusBadGateway)
}

func (p *Proxy) doUpstreamAttempt(r *http.Request, bodyBytes []byte) (*http.Response, []byte, error) {
	p.upstreamCalls.Add(1)
	ctx, cancel := context.WithTimeout(r.Context(), p.attemptTimeout)
	defer cancel()

	target := *p.upstream
	target.Path = r.URL.Path
	target.RawQuery = r.URL.RawQuery

	var bodyReader io.Reader
	if len(bodyBytes) > 0 {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	upReq, err := http.NewRequestWithContext(ctx, r.Method, target.String(), bodyReader)
	if err != nil {
		return nil, nil, err
	}
	for k, vals := range r.Header {
		for _, v := range vals {
			upReq.Header.Add(k, v)
		}
	}

	resp, err := p.client.Do(upReq)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, nil, readErr
	}
	return resp, respBody, nil
}

func copyResponse(w http.ResponseWriter, resp *http.Response, body []byte) {
	for k, vals := range resp.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	upstreamRaw := flag.String("upstream", "", "upstream HTTP base URL")
	attemptTimeout := flag.Duration("attempt-timeout", 150*time.Millisecond, "per-attempt upstream timeout")
	maxRetries := flag.Int("max-retries", 2, "max retries for idempotent methods")
	rateRPS := flag.Float64("rate-rps", 10, "per-client token bucket refill rate")
	rateBurst := flag.Int("rate-burst", 5, "per-client token bucket burst")
	cbThreshold := flag.Int("cb-threshold", 3, "consecutive failures to open circuit breaker")
	cbOpenDuration := flag.Duration("cb-open-duration", 300*time.Millisecond, "duration circuit breaker stays open")
	flag.Parse()

	if *upstreamRaw == "" {
		fmt.Fprintln(os.Stderr, "wren-edge: --upstream is required")
		os.Exit(2)
	}
	upURL, err := url.Parse(*upstreamRaw)
	if err != nil || upURL.Scheme == "" || upURL.Host == "" {
		fmt.Fprintf(os.Stderr, "wren-edge: invalid --upstream %q\n", *upstreamRaw)
		os.Exit(2)
	}

	limiter := NewRateLimiter(*rateRPS, *rateBurst)
	breaker := NewCircuitBreaker(*cbThreshold, *cbOpenDuration)
	proxy := NewProxy(upURL, *attemptTimeout, *maxRetries, limiter, breaker)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           proxy.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wren-edge: listen %s: %v\n", *addr, err)
		os.Exit(1)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case <-sigCh:
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "wren-edge: serve error: %v\n", err)
			os.Exit(1)
		}
	}
}
