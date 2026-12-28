// Command wren-rollout rolls out workloads across Ledger's Kubernetes fleet in waves.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dayzero.local/fleet-rollout/internal/rollout"
)

type cliConfig struct {
	kubeconfig        string
	planPath          string
	waveTimeout       time.Duration
	pollInterval      time.Duration
	rollbackOnFailure bool
}

func parseFlags(args []string, stderr io.Writer) (cliConfig, error) {
	var cfg cliConfig
	fs := flag.NewFlagSet("wren-rollout", flag.ContinueOnError)
	fs.SetOutput(stderr)

	fs.StringVar(&cfg.kubeconfig, "kubeconfig", "", "Path to fleet kubeconfig (falls back only to KUBECONFIG env var)")
	fs.StringVar(&cfg.planPath, "plan", "", "Path to JSON rollout plan file")
	fs.DurationVar(&cfg.waveTimeout, "wave-timeout", 60*time.Second, "Maximum time to wait for a wave to become healthy")
	fs.DurationVar(&cfg.pollInterval, "poll-interval", 1*time.Second, "Interval between rollout health checks")
	fs.BoolVar(&cfg.rollbackOnFailure, "rollback-on-failure", true, "Roll back applied clusters if any wave fails")

	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	if cfg.kubeconfig == "" {
		cfg.kubeconfig = os.Getenv("KUBECONFIG")
	}
	if cfg.kubeconfig == "" {
		return cfg, errors.New("kubeconfig is required via --kubeconfig or KUBECONFIG")
	}
	if cfg.planPath == "" {
		return cfg, errors.New("--plan is required")
	}
	if cfg.waveTimeout <= 0 {
		return cfg, errors.New("--wave-timeout must be positive")
	}
	if cfg.pollInterval <= 0 {
		return cfg, errors.New("--poll-interval must be positive")
	}
	return cfg, nil
}

func run(args []string, stdout, stderr io.Writer) int {
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-rollout: %v\n", err)
		return 2
	}

	plan, err := rollout.LoadPlan(cfg.planPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-rollout: %v\n", err)
		return 2
	}

	factory, err := rollout.LoadKubeconfigClients(cfg.kubeconfig, plan)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-rollout: %v\n", err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	rep, execErr := rollout.Execute(ctx, plan, factory, rollout.Options{
		WaveTimeout:       cfg.waveTimeout,
		PollInterval:      cfg.pollInterval,
		RollbackOnFailure: cfg.rollbackOnFailure,
	})

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)

	if execErr != nil {
		_, _ = fmt.Fprintf(stderr, "wren-rollout: %v\n", execErr)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
