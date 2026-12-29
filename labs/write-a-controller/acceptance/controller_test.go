package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	crdName               = "serviceconfigs.platform.ledger.example"
	finalizerName         = "wren.ledger.example/finalizer"
	registryConfigMapName = "wren-service-registry"
)

var (
	serviceConfigGVR = schema.GroupVersionResource{
		Group:    "platform.ledger.example",
		Version:  "v1alpha1",
		Resource: "serviceconfigs",
	}
	crdGVR = schema.GroupVersionResource{
		Group:    "apiextensions.k8s.io",
		Version:  "v1",
		Resource: "customresourcedefinitions",
	}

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
		t.Fatal("DAYZERO_WORK_DIR is not set; run tests via make check LAB=write-a-controller")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("DAYZERO_WORK_DIR %q is not an accessible directory: %v", dir, err)
	}
	return dir
}

func requireKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=write-a-controller first")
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

func newClients(t *testing.T, kc string) (*kubernetes.Clientset, dynamic.Interface) {
	t.Helper()
	restCfg, err := clientcmd.BuildConfigFromFlags("", kc)
	if err != nil {
		t.Fatalf("load kubeconfig %q: %v", kc, err)
	}
	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create kubernetes clientset: %v", err)
	}
	dyn, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create dynamic client: %v", err)
	}
	return cs, dyn
}

func ensureBuiltBinary(t *testing.T) string {
	t.Helper()
	workDir := requireWorkDir(t)
	binBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "dayzero-wren-operator-bin-*")
		if err != nil {
			binBuildErr = fmt.Errorf("create temp dir for binary: %w", err)
			return
		}
		binDir = dir
		target := filepath.Join(dir, "wren-operator")
		cmd := exec.Command("go", "build", "-race", "-o", target, "./cmd/wren-operator")
		cmd.Dir = workDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			binBuildErr = fmt.Errorf("go build -race ./cmd/wren-operator failed: %v\n%s", err, string(out))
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
		if !ok {
			continue
		}
		if k == "KUBECONFIG" || k == "KUBECACHEDIR" {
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

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free loopback port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func applyManifests(t *testing.T, kc string, workDir string) {
	t.Helper()
	crdPath := filepath.Join(workDir, "config", "crd", "serviceconfigs.yaml")
	policyPath := filepath.Join(workDir, "config", "policy", "validating-admission-policy.yaml")

	for _, p := range []string{crdPath, policyPath} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("required manifest %q missing: %v", p, err)
		}
		cmd := exec.Command("kubectl", "--kubeconfig", kc, "apply", "-f", p)
		cmd.Env = baseChildEnv(map[string]string{"KUBECONFIG": kc})
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("kubectl apply -f %s failed: %v\n%s", p, err, string(out))
		}
	}

	_, dyn := newClients(t, kc)
	waitUntil(t, 30*time.Second, "CRD Established", func() (bool, error) {
		obj, err := dyn.Resource(crdGVR).Get(context.Background(), crdName, metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		conds, found, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
		if !found {
			return false, nil
		}
		for _, c := range conds {
			m, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if m["type"] == "Established" && m["status"] == "True" {
				return true, nil
			}
		}
		return false, nil
	})
}

func createTestNamespace(t *testing.T, cs *kubernetes.Clientset, prefix string) string {
	t.Helper()
	nsName := fmt.Sprintf("dayzero-%s-%d", prefix, time.Now().UnixNano()%1_000_000)
	_, err := cs.CoreV1().Namespaces().Create(context.Background(), &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: nsName},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("create namespace %s: %v", nsName, err)
	}
	t.Cleanup(func() {
		// Strip any leftover finalizers on ServiceConfigs in this namespace before deleting it.
		kc := os.Getenv("DAYZERO_KUBECONFIG")
		if kc != "" {
			if restCfg, err := clientcmd.BuildConfigFromFlags("", kc); err == nil {
				if dyn, err := dynamic.NewForConfig(restCfg); err == nil {
					if list, err := dyn.Resource(serviceConfigGVR).Namespace(nsName).List(context.Background(), metav1.ListOptions{}); err == nil {
						for i := range list.Items {
							item := list.Items[i]
							if len(item.GetFinalizers()) > 0 {
								item.SetFinalizers(nil)
								_, _ = dyn.Resource(serviceConfigGVR).Namespace(nsName).Update(context.Background(), &item, metav1.UpdateOptions{})
							}
						}
					}
				}
			}
		}
		_ = cs.CoreV1().Namespaces().Delete(context.Background(), nsName, metav1.DeleteOptions{})
	})
	return nsName
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, fn func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := fn()
		if err != nil {
			lastErr = err
		} else if ok {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	if lastErr != nil {
		t.Fatalf("timed out after %v waiting for %s (last error: %v)", timeout, desc, lastErr)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func newServiceConfigObj(ns, name, serviceName, env string, replicas, port int64, logLevel string) *unstructured.Unstructured {
	spec := map[string]any{
		"serviceName": serviceName,
		"environment": env,
		"replicas":    replicas,
		"port":        port,
	}
	if logLevel != "" {
		spec["logLevel"] = logLevel
	}
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "platform.ledger.example/v1alpha1",
			"kind":       "ServiceConfig",
			"metadata": map[string]any{
				"name":      name,
				"namespace": ns,
			},
			"spec": spec,
		},
	}
}

type runningOperator struct {
	cmd       *exec.Cmd
	stdout    bytes.Buffer
	stderr    bytes.Buffer
	probeAddr string
	waitDone  chan error
	stopped   bool
}

func startOperator(t *testing.T, bin string, kc string, extraArgs ...string) *runningOperator {
	t.Helper()
	probePort := pickFreePort(t)
	probeAddr := fmt.Sprintf("127.0.0.1:%d", probePort)
	args := []string{
		"--kubeconfig", kc,
		"--health-probe-bind-address", probeAddr,
		"--metrics-bind-address", "0",
	}
	args = append(args, extraArgs...)

	op := &runningOperator{
		cmd:       exec.Command(bin, args...),
		probeAddr: probeAddr,
		waitDone:  make(chan error, 1),
	}
	op.cmd.Env = baseChildEnv(nil)
	op.cmd.Stdout = &op.stdout
	op.cmd.Stderr = &op.stderr

	if err := op.cmd.Start(); err != nil {
		t.Fatalf("start wren-operator: %v", err)
	}
	go func() {
		op.waitDone <- op.cmd.Wait()
	}()

	t.Cleanup(func() {
		if !op.stopped {
			_ = op.stopGracefully(t)
		}
	})

	// Wait until /healthz responds 200.
	client := &http.Client{
		Timeout:   500 * time.Millisecond,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	waitUntil(t, 15*time.Second, "operator /healthz 200", func() (bool, error) {
		select {
		case err := <-op.waitDone:
			op.stopped = true
			return false, fmt.Errorf("operator exited early: %v\nstdout:\n%s\nstderr:\n%s", err, op.stdout.String(), op.stderr.String())
		default:
		}
		resp, err := client.Get("http://" + op.probeAddr + "/healthz")
		if err != nil {
			return false, nil
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK, nil
	})
	return op
}

func (op *runningOperator) stopGracefully(t *testing.T) int {
	t.Helper()
	if op.stopped {
		return 0
	}
	op.stopped = true
	_ = op.cmd.Process.Signal(syscall.SIGTERM)
	var waitErr error
	select {
	case waitErr = <-op.waitDone:
	case <-time.After(5 * time.Second):
		_ = op.cmd.Process.Kill()
		<-op.waitDone
		t.Fatalf("wren-operator did not exit within 5s after SIGTERM\nstderr:\n%s", op.stderr.String())
	}
	if strings.Contains(op.stderr.String(), "WARNING: DATA RACE") {
		t.Fatalf("data race detected in wren-operator:\n%s", op.stderr.String())
	}
	if waitErr == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return exitErr.ExitCode()
	}
	t.Fatalf("unexpected wait error: %v", waitErr)
	return -1
}

func (op *runningOperator) killHard(t *testing.T) {
	t.Helper()
	if op.stopped {
		return
	}
	op.stopped = true
	_ = op.cmd.Process.Signal(syscall.SIGKILL)
	<-op.waitDone
}

func waitForReadyStatus(t *testing.T, dyn dynamic.Interface, ns, name string, wantGen int64) *unstructured.Unstructured {
	t.Helper()
	var got *unstructured.Unstructured
	waitUntil(t, 20*time.Second, fmt.Sprintf("ServiceConfig %s/%s Ready=True observedGeneration=%d", ns, name, wantGen), func() (bool, error) {
		obj, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		obsGen, found, _ := unstructured.NestedInt64(obj.Object, "status", "observedGeneration")
		if !found || obsGen != wantGen {
			return false, nil
		}
		cmName, _, _ := unstructured.NestedString(obj.Object, "status", "configMapName")
		registered, _, _ := unstructured.NestedBool(obj.Object, "status", "registered")
		if cmName != name+"-config" || !registered {
			return false, nil
		}
		conds, found, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
		if !found {
			return false, nil
		}
		for _, c := range conds {
			m, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if m["type"] == "Ready" && m["status"] == "True" && m["reason"] == "Reconciled" {
				got = obj
				return true, nil
			}
		}
		return false, nil
	})
	return got
}

func Test01_BuildAndRaceClean(t *testing.T) {
	workDir := requireWorkDir(t)

	outBin := filepath.Join(t.TempDir(), "wren-operator")
	buildCmd := exec.Command("go", "build", "-race", "-o", outBin, "./cmd/wren-operator")
	buildCmd.Dir = workDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("expected ./cmd/wren-operator to build cleanly with -race, got error: %v\n%s", err, string(out))
	}

	testCmd := exec.Command("go", "test", "-race", "-count=1", "./...")
	testCmd.Dir = workDir
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("expected go test -race ./... in workspace to pass, got error: %v\n%s", err, string(out))
	}
}

func Test02_CRDAndCELValidation(t *testing.T) {
	workDir := requireWorkDir(t)
	kc := requireKubeconfig(t)
	applyManifests(t, kc, workDir)

	cs, dyn := newClients(t, kc)
	ns := createTestNamespace(t, cs, "cel")
	ctx := context.Background()

	// Verify CRD has status subresource and printer columns.
	crdObj, err := dyn.Resource(crdGVR).Get(ctx, crdName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get CRD %s: %v", crdName, err)
	}
	versions, _, _ := unstructured.NestedSlice(crdObj.Object, "spec", "versions")
	if len(versions) == 0 {
		t.Fatalf("CRD %s has no versions", crdName)
	}
	v0, _ := versions[0].(map[string]any)
	if _, ok, _ := unstructured.NestedMap(v0, "subresources", "status"); !ok {
		t.Fatalf("CRD %s must enable subresources.status", crdName)
	}
	cols, _, _ := unstructured.NestedSlice(v0, "additionalPrinterColumns")
	if len(cols) < 3 {
		t.Fatalf("CRD %s must define additionalPrinterColumns, found %d", crdName, len(cols))
	}

	// 1. Invalid serviceName rejected by OpenAPI pattern.
	badName := newServiceConfigObj(ns, "bad-name", "legacy-app", "staging", 1, 8080, "info")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, badName, metav1.CreateOptions{}); err == nil {
		t.Fatalf("expected ServiceConfig with non-phoenix serviceName to be rejected")
	}

	// 2. prod with replicas=1 rejected by CRD CEL cross-field rule.
	badProdReplicas := newServiceConfigObj(ns, "bad-prod", "phoenix-api", "prod", 1, 8080, "info")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, badProdReplicas, metav1.CreateOptions{}); err == nil {
		t.Fatalf("expected prod ServiceConfig with replicas=1 to be rejected by CRD CEL validation")
	}

	// 3. ValidatingAdmissionPolicy rejects prod with logLevel=debug (wait briefly for policy cache to sync).
	badProdDebug := newServiceConfigObj(ns, "bad-prod-debug", "phoenix-api", "prod", 2, 8080, "debug")
	waitUntil(t, 10*time.Second, "ValidatingAdmissionPolicy rejects prod debug logLevel", func() (bool, error) {
		_, createErr := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, badProdDebug, metav1.CreateOptions{})
		if createErr != nil {
			return true, nil
		}
		_ = dyn.Resource(serviceConfigGVR).Namespace(ns).Delete(ctx, "bad-prod-debug", metav1.DeleteOptions{})
		return false, nil
	})

	// 4. ValidatingAdmissionPolicy rejects kube-system namespace.
	badNS := newServiceConfigObj("kube-system", "bad-kube-sys", "phoenix-api", "staging", 1, 8080, "info")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace("kube-system").Create(ctx, badNS, metav1.CreateOptions{}); err == nil {
		_ = dyn.Resource(serviceConfigGVR).Namespace("kube-system").Delete(ctx, "bad-kube-sys", metav1.DeleteOptions{})
		t.Fatalf("expected ServiceConfig in kube-system to be rejected by ValidatingAdmissionPolicy")
	}

	// 5. Valid ServiceConfig is admitted, and mutating spec.environment is rejected by CEL transition rule.
	valid := newServiceConfigObj(ns, "phoenix-valid", "phoenix-valid", "staging", 1, 8080, "info")
	created, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, valid, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("expected valid ServiceConfig to be admitted, got error: %v", err)
	}
	if err := unstructured.SetNestedField(created.Object, "prod", "spec", "environment"); err != nil {
		t.Fatalf("set spec.environment: %v", err)
	}
	if err := unstructured.SetNestedField(created.Object, int64(2), "spec", "replicas"); err != nil {
		t.Fatalf("set spec.replicas: %v", err)
	}
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Update(ctx, created, metav1.UpdateOptions{}); err == nil {
		t.Fatalf("expected mutating spec.environment to be rejected by CRD CEL transition rule (self == oldSelf)")
	}
}

func Test03_ReconcileCreateUpdateAndDrift(t *testing.T) {
	workDir := requireWorkDir(t)
	kc := requireKubeconfig(t)
	applyManifests(t, kc, workDir)
	bin := ensureBuiltBinary(t)

	cs, dyn := newClients(t, kc)
	ns := createTestNamespace(t, cs, "reconcile")
	ctx := context.Background()

	op := startOperator(t, bin, kc)

	// 1. Create CR and assert owned ConfigMap, shared registry entry, and status.
	sc := newServiceConfigObj(ns, "phoenix-checkout", "phoenix-checkout", "staging", 2, 8080, "info")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, sc, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create ServiceConfig: %v", err)
	}

	waitForReadyStatus(t, dyn, ns, "phoenix-checkout", 1)

	cm, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, "phoenix-checkout-config", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get owned ConfigMap: %v", err)
	}
	if cm.Data["SERVICE_NAME"] != "phoenix-checkout" || cm.Data["ENVIRONMENT"] != "staging" ||
		cm.Data["REPLICAS"] != "2" || cm.Data["PORT"] != "8080" || cm.Data["LOG_LEVEL"] != "info" {
		t.Fatalf("unexpected owned ConfigMap data: %+v", cm.Data)
	}
	if cm.Labels["app.kubernetes.io/managed-by"] != "wren-operator" ||
		cm.Labels["platform.ledger.example/service"] != "phoenix-checkout" {
		t.Fatalf("unexpected owned ConfigMap labels: %+v", cm.Labels)
	}
	if len(cm.OwnerReferences) != 1 || cm.OwnerReferences[0].Kind != "ServiceConfig" ||
		cm.OwnerReferences[0].Name != "phoenix-checkout" || cm.OwnerReferences[0].Controller == nil || !*cm.OwnerReferences[0].Controller {
		t.Fatalf("expected controller ownerReference to ServiceConfig phoenix-checkout, got %+v", cm.OwnerReferences)
	}

	reg, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, registryConfigMapName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get shared registry ConfigMap: %v", err)
	}
	if len(reg.OwnerReferences) != 0 {
		t.Fatalf("shared registry ConfigMap %s must not have ownerReferences, got %+v", registryConfigMapName, reg.OwnerReferences)
	}
	if reg.Data["phoenix-checkout"] != "phoenix-checkout:staging:8080:2" {
		t.Fatalf("unexpected registry entry: %q", reg.Data["phoenix-checkout"])
	}

	// 2. Update CR spec and assert convergence.
	cur, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Get(ctx, "phoenix-checkout", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get ServiceConfig for update: %v", err)
	}
	_ = unstructured.SetNestedField(cur.Object, int64(4), "spec", "replicas")
	_ = unstructured.SetNestedField(cur.Object, int64(9090), "spec", "port")
	_ = unstructured.SetNestedField(cur.Object, "warn", "spec", "logLevel")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Update(ctx, cur, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update ServiceConfig: %v", err)
	}

	waitForReadyStatus(t, dyn, ns, "phoenix-checkout", 2)

	waitUntil(t, 10*time.Second, "updated owned ConfigMap and registry", func() (bool, error) {
		gotCM, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, "phoenix-checkout-config", metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		gotReg, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, registryConfigMapName, metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		return gotCM.Data["REPLICAS"] == "4" && gotCM.Data["PORT"] == "9090" && gotCM.Data["LOG_LEVEL"] == "warn" &&
			gotReg.Data["phoenix-checkout"] == "phoenix-checkout:staging:9090:4", nil
	})

	// 3. Drift self-healing: mutate owned ConfigMap and verify automatic repair.
	cm, err = cs.CoreV1().ConfigMaps(ns).Get(ctx, "phoenix-checkout-config", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get owned ConfigMap for drift: %v", err)
	}
	cm.Data["PORT"] = "9999"
	if _, err := cs.CoreV1().ConfigMaps(ns).Update(ctx, cm, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("drift owned ConfigMap: %v", err)
	}
	waitUntil(t, 10*time.Second, "drift repaired to PORT=9090", func() (bool, error) {
		gotCM, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, "phoenix-checkout-config", metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		return gotCM.Data["PORT"] == "9090", nil
	})

	// 4. Delete owned ConfigMap and verify automatic recreation.
	if err := cs.CoreV1().ConfigMaps(ns).Delete(ctx, "phoenix-checkout-config", metav1.DeleteOptions{}); err != nil {
		t.Fatalf("delete owned ConfigMap: %v", err)
	}
	waitUntil(t, 10*time.Second, "owned ConfigMap recreated", func() (bool, error) {
		gotCM, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, "phoenix-checkout-config", metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		return gotCM.Data["PORT"] == "9090" && gotCM.Data["REPLICAS"] == "4", nil
	})

	if code := op.stopGracefully(t); code != 0 {
		t.Fatalf("expected clean exit 0, got %d", code)
	}
}

func Test04_FinalizerCleanupOnDelete(t *testing.T) {
	workDir := requireWorkDir(t)
	kc := requireKubeconfig(t)
	applyManifests(t, kc, workDir)
	bin := ensureBuiltBinary(t)

	cs, dyn := newClients(t, kc)
	ns := createTestNamespace(t, cs, "finalizer")
	ctx := context.Background()

	op1 := startOperator(t, bin, kc)

	sc := newServiceConfigObj(ns, "phoenix-payments", "phoenix-payments", "prod", 2, 8443, "info")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, sc, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create ServiceConfig: %v", err)
	}
	got := waitForReadyStatus(t, dyn, ns, "phoenix-payments", 1)

	if !slices.Contains(got.GetFinalizers(), finalizerName) {
		t.Fatalf("expected finalizer %q on ServiceConfig, got %v", finalizerName, got.GetFinalizers())
	}

	// Stop operator, delete CR, and confirm finalizer holds the CR in terminating state.
	if code := op1.stopGracefully(t); code != 0 {
		t.Fatalf("expected clean exit 0 stopping first operator, got %d", code)
	}

	if err := dyn.Resource(serviceConfigGVR).Namespace(ns).Delete(ctx, "phoenix-payments", metav1.DeleteOptions{}); err != nil {
		t.Fatalf("delete ServiceConfig: %v", err)
	}

	time.Sleep(1 * time.Second)
	stuck, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Get(ctx, "phoenix-payments", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected ServiceConfig to remain held by finalizer while operator is stopped, got error: %v", err)
	}
	if stuck.GetDeletionTimestamp() == nil {
		t.Fatalf("expected non-nil deletionTimestamp while waiting for finalizer")
	}
	if !slices.Contains(stuck.GetFinalizers(), finalizerName) {
		t.Fatalf("expected finalizer %q still present while operator is stopped, got %v", finalizerName, stuck.GetFinalizers())
	}

	// Restart operator and confirm finalizer cleans up shared registry entry and completes deletion.
	op2 := startOperator(t, bin, kc)

	waitUntil(t, 20*time.Second, "ServiceConfig deleted after finalizer cleanup", func() (bool, error) {
		_, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Get(ctx, "phoenix-payments", metav1.GetOptions{})
		return apierrors.IsNotFound(err), nil
	})

	waitUntil(t, 15*time.Second, "registry entry removed and owned ConfigMap garbage collected", func() (bool, error) {
		reg, err := cs.CoreV1().ConfigMaps(ns).Get(ctx, registryConfigMapName, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if _, exists := reg.Data["phoenix-payments"]; exists {
			return false, nil
		}
		_, cmErr := cs.CoreV1().ConfigMaps(ns).Get(ctx, "phoenix-payments-config", metav1.GetOptions{})
		return apierrors.IsNotFound(cmErr), nil
	})

	if code := op2.stopGracefully(t); code != 0 {
		t.Fatalf("expected clean exit 0 stopping second operator, got %d", code)
	}
}

func Test05_LeaderElectionFailover(t *testing.T) {
	workDir := requireWorkDir(t)
	kc := requireKubeconfig(t)
	applyManifests(t, kc, workDir)
	bin := ensureBuiltBinary(t)

	cs, dyn := newClients(t, kc)
	ns := createTestNamespace(t, cs, "leader")
	ctx := context.Background()
	leaseID := fmt.Sprintf("wren-leader-%d", time.Now().UnixNano()%1_000_000)

	commonFlags := []string{
		"--leader-elect=true",
		"--leader-election-id", leaseID,
		"--leader-election-namespace", ns,
		"--lease-duration", "4s",
		"--renew-deadline", "3s",
		"--retry-period", "1s",
	}

	repA := startOperator(t, bin, kc, append(slices.Clone(commonFlags), "--leader-election-identity", "replica-a")...)
	repB := startOperator(t, bin, kc, append(slices.Clone(commonFlags), "--leader-election-identity", "replica-b")...)

	var initialLeader string
	waitUntil(t, 15*time.Second, "initial leader acquires Lease", func() (bool, error) {
		lease, err := cs.CoordinationV1().Leases(ns).Get(ctx, leaseID, metav1.GetOptions{})
		if err != nil || lease.Spec.HolderIdentity == nil {
			return false, nil
		}
		holder := *lease.Spec.HolderIdentity
		if holder == "replica-a" || holder == "replica-b" {
			initialLeader = holder
			return true, nil
		}
		return false, nil
	})

	// Initial leader reconciles phoenix-api.
	sc1 := newServiceConfigObj(ns, "phoenix-api", "phoenix-api", "staging", 2, 8080, "info")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, sc1, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create phoenix-api: %v", err)
	}
	waitForReadyStatus(t, dyn, ns, "phoenix-api", 1)

	// Hard-kill the active leader to force Lease expiry failover.
	var expectedNewLeader string
	var survivor *runningOperator
	if initialLeader == "replica-a" {
		repA.killHard(t)
		expectedNewLeader = "replica-b"
		survivor = repB
	} else {
		repB.killHard(t)
		expectedNewLeader = "replica-a"
		survivor = repA
	}

	waitUntil(t, 20*time.Second, fmt.Sprintf("standby %s acquires Lease", expectedNewLeader), func() (bool, error) {
		lease, err := cs.CoordinationV1().Leases(ns).Get(ctx, leaseID, metav1.GetOptions{})
		if err != nil || lease.Spec.HolderIdentity == nil {
			return false, nil
		}
		return *lease.Spec.HolderIdentity == expectedNewLeader, nil
	})

	// New leader reconciles phoenix-ledger.
	sc2 := newServiceConfigObj(ns, "phoenix-ledger", "phoenix-ledger", "prod", 3, 8081, "warn")
	if _, err := dyn.Resource(serviceConfigGVR).Namespace(ns).Create(ctx, sc2, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create phoenix-ledger: %v", err)
	}
	waitForReadyStatus(t, dyn, ns, "phoenix-ledger", 1)

	if code := survivor.stopGracefully(t); code != 0 {
		t.Fatalf("expected clean exit 0 from surviving leader, got %d", code)
	}
}

func Test06_CleanShutdownAndKubeconfigIsolation(t *testing.T) {
	workDir := requireWorkDir(t)
	kc := requireKubeconfig(t)
	applyManifests(t, kc, workDir)
	bin := ensureBuiltBinary(t)

	// 1. Binary must exit 2 when neither --kubeconfig nor KUBECONFIG is set, even if $HOME/.kube/config exists.
	fakeHome := t.TempDir()
	fakeKubeDir := filepath.Join(fakeHome, ".kube")
	if err := os.MkdirAll(fakeKubeDir, 0o700); err != nil {
		t.Fatalf("mkdir fake .kube: %v", err)
	}
	kcBytes, err := os.ReadFile(kc)
	if err != nil {
		t.Fatalf("read live kubeconfig: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fakeKubeDir, "config"), kcBytes, 0o600); err != nil {
		t.Fatalf("write fake .kube/config: %v", err)
	}

	cmd := exec.Command(bin, "--health-probe-bind-address", "0", "--metrics-bind-address", "0")
	cmd.Env = baseChildEnv(map[string]string{"HOME": fakeHome})
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run binary without kubeconfig: %v", err)
		}
	}
	if code != 2 {
		t.Fatalf("expected exit code 2 when neither --kubeconfig nor KUBECONFIG is set, got %d\nstderr:\n%s", code, stderr.String())
	}

	// 2. Clean SIGTERM shutdown returns exit code 0 with zero race warnings.
	op := startOperator(t, bin, kc)
	probeClient := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	resp, err := probeClient.Get("http://" + op.probeAddr + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected /readyz 200, got %d", resp.StatusCode)
	}

	if exitCode := op.stopGracefully(t); exitCode != 0 {
		t.Fatalf("expected exit code 0 on SIGTERM, got %d\nstderr:\n%s", exitCode, op.stderr.String())
	}
}
