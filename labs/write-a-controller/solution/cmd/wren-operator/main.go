// Command wren-operator reconciles Ledger ServiceConfig custom resources.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	coordinationv1client "k8s.io/client-go/kubernetes/typed/coordination/v1"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"dayzero.local/write-a-controller/api/v1alpha1"
	"dayzero.local/write-a-controller/internal/controller"
)

type config struct {
	kubeconfig             string
	metricsAddr            string
	healthProbeAddr        string
	leaderElect            bool
	leaderElectionID       string
	leaderElectionNS       string
	leaderElectionIdentity string
	leaseDuration          time.Duration
	renewDeadline          time.Duration
	retryPeriod            time.Duration
}

func parseFlags(args []string, stderr io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("wren-operator", flag.ContinueOnError)
	fs.SetOutput(stderr)

	fs.StringVar(&cfg.kubeconfig, "kubeconfig", "", "Path to kubeconfig file (falls back only to KUBECONFIG env var)")
	fs.StringVar(&cfg.metricsAddr, "metrics-bind-address", "0", "Address for metrics endpoint (0 disables)")
	fs.StringVar(&cfg.healthProbeAddr, "health-probe-bind-address", "127.0.0.1:8081", "Address for /healthz and /readyz probes (0 disables)")
	fs.BoolVar(&cfg.leaderElect, "leader-elect", false, "Enable leader election for controller manager")
	fs.StringVar(&cfg.leaderElectionID, "leader-election-id", "wren-operator-leader", "Name of the Lease used for leader election")
	fs.StringVar(&cfg.leaderElectionNS, "leader-election-namespace", "default", "Namespace of the Lease used for leader election")
	fs.StringVar(&cfg.leaderElectionIdentity, "leader-election-identity", "", "Explicit holderIdentity for the Lease (defaults to hostname)")
	fs.DurationVar(&cfg.leaseDuration, "lease-duration", 15*time.Second, "Leader election lease duration")
	fs.DurationVar(&cfg.renewDeadline, "renew-deadline", 10*time.Second, "Leader election renew deadline")
	fs.DurationVar(&cfg.retryPeriod, "retry-period", 2*time.Second, "Leader election retry period")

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
	if cfg.leaseDuration <= 0 || cfg.renewDeadline <= 0 || cfg.retryPeriod <= 0 {
		return cfg, errors.New("leader election durations must be positive")
	}
	if cfg.renewDeadline >= cfg.leaseDuration {
		return cfg, errors.New("renew-deadline must be less than lease-duration")
	}
	if cfg.retryPeriod >= cfg.renewDeadline {
		return cfg, errors.New("retry-period must be less than renew-deadline")
	}
	if cfg.leaderElect && (cfg.leaderElectionID == "" || cfg.leaderElectionNS == "") {
		return cfg, errors.New("leader-election-id and leader-election-namespace are required when --leader-elect is set")
	}
	return cfg, nil
}

func run(args []string, stderr io.Writer) int {
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: %v\n", err)
		return 2
	}

	if _, err := os.Stat(cfg.kubeconfig); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: kubeconfig %q: %v\n", cfg.kubeconfig, err)
		return 2
	}

	restCfg, err := clientcmd.BuildConfigFromFlags("", cfg.kubeconfig)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: load kubeconfig: %v\n", err)
		return 2
	}

	logger := logr.FromSlogHandler(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctrl.SetLogger(logger)

	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: register corev1 scheme: %v\n", err)
		return 1
	}
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: register v1alpha1 scheme: %v\n", err)
		return 1
	}

	mgrOpts := ctrl.Options{
		Scheme:                        scheme,
		Metrics:                       metricsserver.Options{BindAddress: cfg.metricsAddr},
		HealthProbeBindAddress:        cfg.healthProbeAddr,
		LeaderElection:                cfg.leaderElect,
		LeaderElectionID:              cfg.leaderElectionID,
		LeaderElectionNamespace:       cfg.leaderElectionNS,
		LeaderElectionReleaseOnCancel: true,
		LeaseDuration:                 &cfg.leaseDuration,
		RenewDeadline:                 &cfg.renewDeadline,
		RetryPeriod:                   &cfg.retryPeriod,
	}

	if cfg.leaderElect && cfg.leaderElectionIdentity != "" {
		coordClient, err := coordinationv1client.NewForConfig(restCfg)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "wren-operator: create coordination client: %v\n", err)
			return 1
		}
		mgrOpts.LeaderElectionResourceLockInterface = &resourcelock.LeaseLock{
			LeaseMeta: metav1.ObjectMeta{
				Name:      cfg.leaderElectionID,
				Namespace: cfg.leaderElectionNS,
			},
			Client: coordClient,
			LockConfig: resourcelock.ResourceLockConfig{
				Identity: cfg.leaderElectionIdentity,
			},
		}
	}

	mgr, err := ctrl.NewManager(restCfg, mgrOpts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: create manager: %v\n", err)
		return 1
	}

	reconciler := &controller.ServiceConfigReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
	}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: setup controller: %v\n", err)
		return 1
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: add healthz check: %v\n", err)
		return 1
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: add readyz check: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := mgr.Start(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "wren-operator: manager exited with error: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}
