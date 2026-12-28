package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	goodPauseImage           = "registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a"
	badPauseImage            = "registry.k8s.io/pause:nonexistent-dayzero-tag-9999"
	releaseVersionAnnotation = "platform.ledger.example/release-version"
)

type rolloutReport struct {
	Status         string `json:"status"`
	ReleaseVersion string `json:"release_version"`
	RolledBack     bool   `json:"rolled_back"`
	Waves          []struct {
		Name        string `json:"name"`
		Status      string `json:"status"`
		StartedAt   string `json:"started_at"`
		CompletedAt string `json:"completed_at"`
		Clusters    []struct {
			Name            string `json:"name"`
			Status          string `json:"status"`
			PreviousVersion string `json:"previous_version"`
			CurrentVersion  string `json:"current_version"`
			Error           string `json:"error"`
		} `json:"clusters"`
	} `json:"waves"`
}

var (
	binBuildOnce sync.Once
	binDir       string
	binPath      string
	binBuildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		_ = os.RemoveAll(binDir)
	}
	os.Exit(code)
}

func requireWorkDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("DAYZERO_WORK_DIR")
	if dir == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set; run tests via make check LAB=fleet-rollout")
	}
	return dir
}

func requireFleetKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=fleet-rollout first")
	}
	absKC, err := filepath.Abs(kc)
	if err != nil {
		t.Fatalf("resolve DAYZERO_KUBECONFIG %q: %v", kc, err)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		forbidden := filepath.Clean(filepath.Join(home, ".kube")) + string(filepath.Separator)
		if strings.HasPrefix(absKC, forbidden) || absKC == filepath.Clean(filepath.Join(home, ".kube")) {
			t.Fatalf("DAYZERO_KUBECONFIG %q must not point inside %s", absKC, forbidden)
		}
	}
	if _, err := os.Stat(absKC); err != nil {
		t.Fatalf("DAYZERO_KUBECONFIG %q does not exist: %v", absKC, err)
	}
	return absKC
}

func ensureBuiltBinary(t *testing.T) string {
	t.Helper()
	workDir := requireWorkDir(t)
	binBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "dayzero-wren-rollout-bin-*")
		if err != nil {
			binBuildErr = err
			return
		}
		binDir = dir
		target := filepath.Join(dir, "wren-rollout")
		cmd := exec.Command("go", "build", "-race", "-o", target, "./cmd/wren-rollout")
		cmd.Dir = workDir
		if out, err := cmd.CombinedOutput(); err != nil {
			binBuildErr = fmt.Errorf("go build -race ./cmd/wren-rollout failed: %v\n%s", err, string(out))
			return
		}
		binPath = target
	})
	if binBuildErr != nil {
		t.Fatalf("%v", binBuildErr)
	}
	return binPath
}

func baseChildEnv(extra map[string]string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "KUBECONFIG" || k == "KUBECACHEDIR" {
			continue
		}
		if _, override := extra[k]; override {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

func runBinary(t *testing.T, bin string, envOverrides map[string]string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = baseChildEnv(envOverrides)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("execute %s: %v", bin, err)
		}
	}
	if strings.Contains(stderr.String(), "WARNING: DATA RACE") {
		t.Fatalf("data race detected:\n%s", stderr.String())
	}
	return code, stdout.String(), stderr.String()
}

func clientForContext(t *testing.T, kc, ctxName string) *kubernetes.Clientset {
	t.Helper()
	rawCfg, err := clientcmd.LoadFromFile(kc)
	if err != nil {
		t.Fatalf("load kubeconfig %q: %v", kc, err)
	}
	cc := clientcmd.NewNonInteractiveClientConfig(*rawCfg, ctxName, &clientcmd.ConfigOverrides{}, nil)
	restCfg, err := cc.ClientConfig()
	if err != nil {
		t.Fatalf("client config for %q: %v", ctxName, err)
	}
	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("clientset for %q: %v", ctxName, err)
	}
	return cs
}

func writePlan(t *testing.T, planJSON string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(p, []byte(planJSON), 0o600); err != nil {
		t.Fatalf("write plan: %v", err)
	}
	return p
}

func getDeployment(t *testing.T, kc, ctxName, ns, name string) *appsv1.Deployment {
	t.Helper()
	cs := clientForContext(t, kc, ctxName)
	dep, err := cs.AppsV1().Deployments(ns).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get deployment %s/%s in %s: %v", ns, name, ctxName, err)
	}
	return dep
}

func Test01_BuildAndRaceClean(t *testing.T) {
	workDir := requireWorkDir(t)
	outBin := filepath.Join(t.TempDir(), "wren-rollout")
	buildCmd := exec.Command("go", "build", "-race", "-o", outBin, "./cmd/wren-rollout")
	buildCmd.Dir = workDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build -race ./cmd/wren-rollout failed: %v\n%s", err, string(out))
	}

	testCmd := exec.Command("go", "test", "-race", "-count=1", "./...")
	testCmd.Dir = workDir
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("go test -race ./... failed: %v\n%s", err, string(out))
	}
}

func Test02_WaveOrderedRolloutV1(t *testing.T) {
	bin := ensureBuiltBinary(t)
	kc := requireFleetKubeconfig(t)

	planPath := writePlan(t, fmt.Sprintf(`{
  "namespace": "phoenix",
  "deployment": "phoenix-api",
  "image": %q,
  "replicas": 1,
  "release_version": "v1.0.0",
  "waves": [
    {"name": "canary", "clusters": ["ledger-staging"]},
    {"name": "prod-us", "clusters": ["ledger-us-east"]},
    {"name": "prod-eu", "clusters": ["ledger-eu-west"]}
  ]
}`, goodPauseImage))

	code, stdout, stderr := runBinary(t, bin, nil,
		"--kubeconfig", kc,
		"--plan", planPath,
		"--wave-timeout", "90s",
		"--poll-interval", "1s",
	)
	if code != 0 {
		t.Fatalf("expected exit 0 for v1.0.0 rollout, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	var rep rolloutReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("parse JSON report: %v\nstdout:\n%s", err, stdout)
	}
	if rep.Status != "succeeded" || rep.RolledBack || len(rep.Waves) != 3 {
		t.Fatalf("unexpected rollout report: %+v", rep)
	}

	// Verify strict sequential wave ordering via timestamps.
	for i := 0; i < len(rep.Waves)-1; i++ {
		endCur, err := time.Parse(time.RFC3339Nano, rep.Waves[i].CompletedAt)
		if err != nil {
			t.Fatalf("parse wave %d completed_at %q: %v", i, rep.Waves[i].CompletedAt, err)
		}
		startNext, err := time.Parse(time.RFC3339Nano, rep.Waves[i+1].StartedAt)
		if err != nil {
			t.Fatalf("parse wave %d started_at %q: %v", i+1, rep.Waves[i+1].StartedAt, err)
		}
		if startNext.Before(endCur) {
			t.Errorf("wave %d started (%v) before wave %d completed (%v)", i+1, startNext, i, endCur)
		}
	}

	for _, c := range []string{"ledger-staging", "ledger-us-east", "ledger-eu-west"} {
		dep := getDeployment(t, kc, c, "phoenix", "phoenix-api")
		if dep.Status.AvailableReplicas != 1 {
			t.Errorf("cluster %s: expected 1 available replica, got %d", c, dep.Status.AvailableReplicas)
		}
		if dep.Annotations[releaseVersionAnnotation] != "v1.0.0" {
			t.Errorf("cluster %s: expected release annotation v1.0.0, got %q", c, dep.Annotations[releaseVersionAnnotation])
		}
	}
}

func Test03_IdempotentRerun(t *testing.T) {
	bin := ensureBuiltBinary(t)
	kc := requireFleetKubeconfig(t)

	planPath := writePlan(t, fmt.Sprintf(`{
  "namespace": "phoenix",
  "deployment": "phoenix-api",
  "image": %q,
  "replicas": 1,
  "release_version": "v1.0.0",
  "waves": [
    {"name": "canary", "clusters": ["ledger-staging"]},
    {"name": "prod-us", "clusters": ["ledger-us-east"]},
    {"name": "prod-eu", "clusters": ["ledger-eu-west"]}
  ]
}`, goodPauseImage))

	genBefore := getDeployment(t, kc, "ledger-staging", "phoenix", "phoenix-api").Generation

	code, stdout, stderr := runBinary(t, bin, nil,
		"--kubeconfig", kc,
		"--plan", planPath,
		"--wave-timeout", "30s",
		"--poll-interval", "1s",
	)
	if code != 0 {
		t.Fatalf("expected exit 0 on idempotent rerun, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	genAfter := getDeployment(t, kc, "ledger-staging", "phoenix", "phoenix-api").Generation
	if genAfter != genBefore {
		t.Errorf("expected idempotent rerun not to bump generation (before=%d after=%d)", genBefore, genAfter)
	}
}

func Test04_CanaryFailureHaltsAndRollsBack(t *testing.T) {
	bin := ensureBuiltBinary(t)
	kc := requireFleetKubeconfig(t)

	usGenBefore := getDeployment(t, kc, "ledger-us-east", "phoenix", "phoenix-api").Generation
	euGenBefore := getDeployment(t, kc, "ledger-eu-west", "phoenix", "phoenix-api").Generation

	badPlan := writePlan(t, fmt.Sprintf(`{
  "namespace": "phoenix",
  "deployment": "phoenix-api",
  "image": %q,
  "replicas": 1,
  "release_version": "v2.0.0-bad",
  "waves": [
    {"name": "canary", "clusters": ["ledger-staging"]},
    {"name": "prod-us", "clusters": ["ledger-us-east"]},
    {"name": "prod-eu", "clusters": ["ledger-eu-west"]}
  ]
}`, badPauseImage))

	code, stdout, stderr := runBinary(t, bin, nil,
		"--kubeconfig", kc,
		"--plan", badPlan,
		"--wave-timeout", "12s",
		"--poll-interval", "1s",
		"--rollback-on-failure=true",
	)
	if code != 1 {
		t.Fatalf("expected exit 1 on canary failure, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	var rep rolloutReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("parse JSON report: %v\nstdout:\n%s", err, stdout)
	}
	if rep.Status != "rolled_back" || !rep.RolledBack {
		t.Fatalf("expected status=rolled_back rolled_back=true, got %+v", rep)
	}
	if len(rep.Waves) != 1 {
		t.Fatalf("expected rollout to halt after canary wave (1 wave), got %d", len(rep.Waves))
	}

	// prod-us and prod-eu must be completely untouched.
	if g := getDeployment(t, kc, "ledger-us-east", "phoenix", "phoenix-api").Generation; g != usGenBefore {
		t.Errorf("ledger-us-east was modified despite canary failure (gen %d -> %d)", usGenBefore, g)
	}
	if g := getDeployment(t, kc, "ledger-eu-west", "phoenix", "phoenix-api").Generation; g != euGenBefore {
		t.Errorf("ledger-eu-west was modified despite canary failure (gen %d -> %d)", euGenBefore, g)
	}

	// ledger-staging must be rolled back to v1.0.0 and healthy.
	stg := getDeployment(t, kc, "ledger-staging", "phoenix", "phoenix-api")
	if stg.Annotations[releaseVersionAnnotation] != "v1.0.0" {
		t.Errorf("expected ledger-staging rolled back to v1.0.0, got %q", stg.Annotations[releaseVersionAnnotation])
	}
	if stg.Spec.Template.Spec.Containers[0].Image != goodPauseImage {
		t.Errorf("expected ledger-staging image restored to %q, got %q", goodPauseImage, stg.Spec.Template.Spec.Containers[0].Image)
	}
}

func Test05_MidFleetFailureRollsBackPriorWaves(t *testing.T) {
	bin := ensureBuiltBinary(t)
	kc := requireFleetKubeconfig(t)

	// Build a temporary kubeconfig adding a dead cluster pointing at a closed loopback port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate closed port: %v", err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()

	rawCfg, err := clientcmd.LoadFromFile(kc)
	if err != nil {
		t.Fatalf("load fleet kubeconfig: %v", err)
	}
	cloned := rawCfg.DeepCopy()
	cloned.Clusters["ledger-dead"] = cloned.Clusters["ledger-us-east"].DeepCopy()
	cloned.Clusters["ledger-dead"].Server = "https://" + closedAddr
	cloned.AuthInfos["ledger-dead"] = cloned.AuthInfos["ledger-us-east"].DeepCopy()
	cloned.Contexts["ledger-dead"] = cloned.Contexts["ledger-us-east"].DeepCopy()
	cloned.Contexts["ledger-dead"].Cluster = "ledger-dead"
	cloned.Contexts["ledger-dead"].AuthInfo = "ledger-dead"

	tmpKC := filepath.Join(t.TempDir(), "fleet-with-dead.kubeconfig")
	if err := clientcmd.WriteToFile(*cloned, tmpKC); err != nil {
		t.Fatalf("write temp kubeconfig: %v", err)
	}

	euGenBefore := getDeployment(t, kc, "ledger-eu-west", "phoenix", "phoenix-api").Generation

	planPath := writePlan(t, fmt.Sprintf(`{
  "namespace": "phoenix",
  "deployment": "phoenix-api",
  "image": %q,
  "replicas": 1,
  "release_version": "v2.1.0",
  "waves": [
    {"name": "canary", "clusters": ["ledger-staging"]},
    {"name": "prod-us", "clusters": ["ledger-us-east", "ledger-dead"]},
    {"name": "prod-eu", "clusters": ["ledger-eu-west"]}
  ]
}`, goodPauseImage))

	code, stdout, stderr := runBinary(t, bin, nil,
		"--kubeconfig", tmpKC,
		"--plan", planPath,
		"--wave-timeout", "30s",
		"--poll-interval", "1s",
		"--rollback-on-failure=true",
	)
	if code != 1 {
		t.Fatalf("expected exit 1 on mid-fleet failure, got %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	var rep rolloutReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("parse JSON report: %v\nstdout:\n%s", err, stdout)
	}
	if rep.Status != "rolled_back" || !rep.RolledBack || len(rep.Waves) != 2 {
		t.Fatalf("expected rolled_back after 2 waves, got %+v", rep)
	}

	// Wave 2 (ledger-eu-west) must never be touched.
	if g := getDeployment(t, kc, "ledger-eu-west", "phoenix", "phoenix-api").Generation; g != euGenBefore {
		t.Errorf("ledger-eu-west was modified despite wave 1 failure (gen %d -> %d)", euGenBefore, g)
	}
	// Wave 0 (ledger-staging) must be rolled back from v2.1.0 to v1.0.0.
	stg := getDeployment(t, kc, "ledger-staging", "phoenix", "phoenix-api")
	if stg.Annotations[releaseVersionAnnotation] != "v1.0.0" {
		t.Errorf("expected ledger-staging rolled back to v1.0.0, got %q", stg.Annotations[releaseVersionAnnotation])
	}
}

func Test06_ValidationAndKubeconfigIsolation(t *testing.T) {
	bin := ensureBuiltBinary(t)
	kc := requireFleetKubeconfig(t)

	unknownPlan := writePlan(t, fmt.Sprintf(`{
  "namespace": "phoenix",
  "deployment": "phoenix-api",
  "image": %q,
  "replicas": 1,
  "release_version": "v1.0.0",
  "waves": [{"name": "bad", "clusters": ["does-not-exist"]}]
}`, goodPauseImage))

	cases := []struct {
		name string
		args []string
	}{
		{name: "unknown context in plan", args: []string{"--kubeconfig", kc, "--plan", unknownPlan}},
		{name: "missing plan flag", args: []string{"--kubeconfig", kc}},
		{name: "zero wave-timeout", args: []string{"--kubeconfig", kc, "--plan", unknownPlan, "--wave-timeout", "0s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, stderr := runBinary(t, bin, nil, tc.args...)
			if code != 2 {
				t.Errorf("%s: expected exit 2, got %d\nstderr:\n%s", tc.name, code, stderr)
			}
		})
	}

	// Never fall back to $HOME/.kube/config when --kubeconfig and KUBECONFIG are unset.
	fakeHome := t.TempDir()
	fakeKubeDir := filepath.Join(fakeHome, ".kube")
	if err := os.MkdirAll(fakeKubeDir, 0o700); err != nil {
		t.Fatalf("mkdir fake .kube: %v", err)
	}
	kcBytes, err := os.ReadFile(kc)
	if err != nil {
		t.Fatalf("read fleet kubeconfig: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fakeKubeDir, "config"), kcBytes, 0o600); err != nil {
		t.Fatalf("write fake .kube/config: %v", err)
	}

	code, _, stderr := runBinary(t, bin, map[string]string{"HOME": fakeHome}, "--plan", unknownPlan)
	if code != 2 {
		t.Fatalf("expected exit 2 without --kubeconfig or KUBECONFIG (even with $HOME/.kube/config), got %d\nstderr:\n%s", code, stderr)
	}
}
