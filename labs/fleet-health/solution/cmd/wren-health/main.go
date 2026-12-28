// Command wren-health checks the health of Ledger's Kubernetes fleet and
// exposes Prometheus metrics in one-shot or server mode.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"dayzero.local/fleet-health/internal/fleet"
)

const (
	exitOK          = 0
	exitUnhealthy   = 1
	exitUsage       = 2
	exitInterrupted = 130
)

type config struct {
	kubeconfig  string
	contexts    string
	concurrency int
	timeout     time.Duration
	metricsOut  string
	serveAddr   string
	interval    time.Duration
}

func run(ctx context.Context, args []string, lookupEnv func(string) string, stdout, stderr io.Writer) int {
	var cfg config
	fs := flag.NewFlagSet("wren-health", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cfg.kubeconfig, "kubeconfig", "", "path to kubeconfig file (falls back only to KUBECONFIG env var)")
	fs.StringVar(&cfg.contexts, "contexts", "", "comma-separated list of contexts to check (default: all)")
	fs.IntVar(&cfg.concurrency, "concurrency", 4, "maximum number of clusters checked concurrently")
	fs.DurationVar(&cfg.timeout, "timeout", 5*time.Second, "per-cluster check timeout")
	fs.StringVar(&cfg.metricsOut, "metrics-out", "", "path to write Prometheus text exposition metrics")
	fs.StringVar(&cfg.serveAddr, "serve", "", "listen address for HTTP /metrics and /healthz server mode")
	fs.DurationVar(&cfg.interval, "interval", 2*time.Second, "check interval in --serve mode")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "wren-health: unexpected positional arguments: %v\n", fs.Args())
		return exitUsage
	}
	if cfg.concurrency <= 0 {
		_, _ = fmt.Fprintf(stderr, "wren-health: --concurrency must be positive (got %d)\n", cfg.concurrency)
		return exitUsage
	}
	if cfg.timeout <= 0 {
		_, _ = fmt.Fprintf(stderr, "wren-health: --timeout must be positive (got %s)\n", cfg.timeout)
		return exitUsage
	}
	if cfg.interval <= 0 {
		_, _ = fmt.Fprintf(stderr, "wren-health: --interval must be positive (got %s)\n", cfg.interval)
		return exitUsage
	}

	kcSpec := cfg.kubeconfig
	fromEnv := false
	if kcSpec == "" {
		kcSpec = lookupEnv("KUBECONFIG")
		fromEnv = true
	}

	targets, err := fleet.LoadTargets(kcSpec, fromEnv, cfg.contexts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-health: %v\n", err)
		return exitUsage
	}

	metrics := fleet.NewMetrics()
	checker := fleet.NewChecker(targets, metrics, cfg.timeout)
	defer checker.Close()

	if cfg.serveAddr != "" {
		return runServer(ctx, cfg, checker, metrics, stderr)
	}
	return runOneShot(ctx, cfg, checker, metrics, stdout, stderr)
}

func runOneShot(ctx context.Context, cfg config, checker *fleet.Checker, metrics *fleet.Metrics, stdout, stderr io.Writer) int {
	report, err := checker.CheckAll(ctx, cfg.concurrency, cfg.timeout)
	if err != nil {
		if ctx.Err() != nil {
			return exitInterrupted
		}
		_, _ = fmt.Fprintf(stderr, "wren-health: check failed: %v\n", err)
		return exitUnhealthy
	}

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-health: encode JSON output: %v\n", err)
		return exitUnhealthy
	}

	if cfg.metricsOut != "" {
		if err := metrics.WriteTextFile(cfg.metricsOut); err != nil {
			_, _ = fmt.Fprintf(stderr, "wren-health: write metrics file: %v\n", err)
			return exitUnhealthy
		}
	}

	if report.Summary.Unhealthy > 0 {
		return exitUnhealthy
	}
	return exitOK
}

func runServer(ctx context.Context, cfg config, checker *fleet.Checker, metrics *fleet.Metrics, stderr io.Writer) int {
	ln, err := net.Listen("tcp", cfg.serveAddr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-health: listen %s: %v\n", cfg.serveAddr, err)
		return exitUnhealthy
	}

	mux := http.NewServeMux()
	mux.Handle("/metrics", metrics.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	loopCtx, cancelLoop := context.WithCancel(ctx)
	var loopWg sync.WaitGroup
	loopWg.Add(1)
	go func() {
		defer loopWg.Done()
		_, _ = checker.CheckAll(loopCtx, cfg.concurrency, cfg.timeout)

		ticker := time.NewTicker(cfg.interval)
		defer ticker.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				_, _ = checker.CheckAll(loopCtx, cfg.concurrency, cfg.timeout)
			}
		}
	}()

	srvErrCh := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			srvErrCh <- serveErr
		}
		close(srvErrCh)
	}()

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-srvErrCh:
	}

	cancelLoop()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	_ = srv.Shutdown(shutdownCtx)
	cancelShutdown()
	loopWg.Wait()

	if serveErr != nil {
		_, _ = fmt.Fprintf(stderr, "wren-health: http server error: %v\n", serveErr)
		return exitUnhealthy
	}
	return exitOK
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}
