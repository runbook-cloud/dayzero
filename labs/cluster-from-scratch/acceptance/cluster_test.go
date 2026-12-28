package acceptance_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const pauseImage = "registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a"

type nodeTopology struct {
	cp1VM   string
	cp2VM   string
	cp3VM   string
	cp1IP   string
	cp2IP   string
	cp3IP   string
	apiPort string
}

func requireStateDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("DAYZERO_STATE_DIR")
	if dir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set; run tests via make check LAB=cluster-from-scratch")
	}
	return dir
}

func loadTopology(t *testing.T) nodeTopology {
	t.Helper()
	path := filepath.Join(requireStateDir(t), "nodes.env")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %q: %v (run make up LAB=cluster-from-scratch first)", path, err)
	}
	defer func() { _ = f.Close() }()

	vals := make(map[string]string)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			vals[k] = v
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read %q: %v", path, err)
	}

	topo := nodeTopology{
		cp1VM:   vals["CP1_VM"],
		cp2VM:   vals["CP2_VM"],
		cp3VM:   vals["CP3_VM"],
		cp1IP:   vals["CP1_IP"],
		cp2IP:   vals["CP2_IP"],
		cp3IP:   vals["CP3_IP"],
		apiPort: vals["API_PORT"],
	}
	if topo.cp1VM == "" || topo.cp2VM == "" || topo.cp3VM == "" ||
		topo.cp1IP == "" || topo.cp2IP == "" || topo.cp3IP == "" || topo.apiPort == "" {
		t.Fatalf("incomplete nodes.env at %q: %+v", path, topo)
	}
	return topo
}

func requireKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; bootstrap your cluster and write the admin kubeconfig to $DAYZERO_STATE_DIR/kubeconfig")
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

func newClientset(t *testing.T) (*kubernetes.Clientset, []byte) {
	t.Helper()
	kc := requireKubeconfig(t)
	restCfg, err := clientcmd.BuildConfigFromFlags("", kc)
	if err != nil {
		t.Fatalf("load kubeconfig %q: %v", kc, err)
	}
	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create clientset: %v", err)
	}
	return cs, restCfg.CAData
}

func limaShell(t *testing.T, vm string, script string) string {
	t.Helper()
	cmd := exec.Command("limactl", "shell", vm, "--", "sudo", "bash", "-c", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("limactl shell %s failed: %v\nscript: %s\noutput:\n%s", vm, err, script, string(out))
	}
	return strings.TrimSpace(string(out))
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
		time.Sleep(1 * time.Second)
	}
	if lastErr != nil {
		t.Fatalf("timed out after %v waiting for %s (last error: %v)", timeout, desc, lastErr)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func Test01_ThreeNodeEtcdQuorum(t *testing.T) {
	topo := loadTopology(t)
	endpoints := fmt.Sprintf("https://%s:2379,https://%s:2379,https://%s:2379", topo.cp1IP, topo.cp2IP, topo.cp3IP)

	healthCmd := fmt.Sprintf(
		"ETCDCTL_API=3 /usr/local/bin/etcdctl --endpoints=%s --cacert=/etc/kubernetes/pki/etcd-ca.crt --cert=/etc/kubernetes/pki/apiserver-etcd-client.crt --key=/etc/kubernetes/pki/apiserver-etcd-client.key endpoint health",
		endpoints,
	)
	healthOut := limaShell(t, topo.cp1VM, healthCmd)
	for _, ip := range []string{topo.cp1IP, topo.cp2IP, topo.cp3IP} {
		want := fmt.Sprintf("https://%s:2379 is healthy", ip)
		if !strings.Contains(healthOut, want) {
			t.Errorf("expected etcd endpoint health to contain %q, got:\n%s", want, healthOut)
		}
	}

	memberCmd := fmt.Sprintf(
		"ETCDCTL_API=3 /usr/local/bin/etcdctl --endpoints=https://%s:2379 --cacert=/etc/kubernetes/pki/etcd-ca.crt --cert=/etc/kubernetes/pki/apiserver-etcd-client.crt --key=/etc/kubernetes/pki/apiserver-etcd-client.key member list",
		topo.cp1IP,
	)
	memberOut := limaShell(t, topo.cp1VM, memberCmd)
	for _, name := range []string{"cp1", "cp2", "cp3"} {
		if !strings.Contains(memberOut, name) {
			t.Errorf("expected etcd member list to include %q, got:\n%s", name, memberOut)
		}
	}
}

func Test02_ThreeAPIServersAndPKI(t *testing.T) {
	topo := loadTopology(t)
	_, caData := newClientset(t)

	// Verify all three kube-apiserver instances respond healthy over TLS with cluster CA.
	for _, node := range []struct {
		name string
		ip   string
	}{
		{"cp1", topo.cp1IP},
		{"cp2", topo.cp2IP},
		{"cp3", topo.cp3IP},
	} {
		checkCmd := fmt.Sprintf(
			"curl -fsS --cacert /etc/kubernetes/pki/ca.crt --cert /etc/kubernetes/pki/apiserver-kubelet-client.crt --key /etc/kubernetes/pki/apiserver-kubelet-client.key https://%s:6443/readyz",
			node.ip,
		)
		out := limaShell(t, topo.cp1VM, checkCmd)
		if out != "ok" {
			t.Errorf("expected /readyz on %s (%s) to return \"ok\", got %q", node.name, node.ip, out)
		}
	}

	// Verify unauthenticated request over host loopback port is rejected with 401 or 403.
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caData) {
		t.Fatal("failed to parse CA certificate from kubeconfig")
	}
	httpClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    pool,
				MinVersion: tls.VersionTLS12,
			},
		},
	}
	resp, err := httpClient.Get(fmt.Sprintf("https://127.0.0.1:%s/api/v1/namespaces", topo.apiPort))
	if err != nil {
		t.Fatalf("GET /api/v1/namespaces over TLS: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected anonymous /api/v1/namespaces to return 401 or 403, got %d", resp.StatusCode)
	}
}

func Test03_ControllerManagerAndSchedulerHA(t *testing.T) {
	topo := loadTopology(t)
	cs, _ := newClientset(t)
	ctx := context.Background()

	for _, vm := range []string{topo.cp1VM, topo.cp2VM, topo.cp3VM} {
		for _, svc := range []string{"kube-controller-manager", "kube-scheduler"} {
			state := limaShell(t, vm, "systemctl is-active "+svc)
			if state != "active" {
				t.Errorf("expected %s active on %s, got %q", svc, vm, state)
			}
		}
	}

	for _, leaseName := range []string{"kube-controller-manager", "kube-scheduler"} {
		waitUntil(t, 30*time.Second, "kube-system Lease "+leaseName, func() (bool, error) {
			lease, err := cs.CoordinationV1().Leases("kube-system").Get(ctx, leaseName, metav1.GetOptions{})
			if err != nil || lease.Spec.HolderIdentity == nil {
				return false, nil
			}
			return *lease.Spec.HolderIdentity != "", nil
		})
	}
}

func Test04_UntaintedNodesAndPodScheduling(t *testing.T) {
	cs, _ := newClientset(t)
	ctx := context.Background()

	waitUntil(t, 45*time.Second, "3 untainted Ready nodes and default ServiceAccount", func() (bool, error) {
		nodes, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, err
		}
		if len(nodes.Items) != 3 {
			return false, fmt.Errorf("expected 3 nodes (cp1, cp2, cp3), got %d", len(nodes.Items))
		}
		seen := make(map[string]bool, 3)
		for _, n := range nodes.Items {
			seen[n.Name] = true
			ready := false
			for _, c := range n.Status.Conditions {
				if c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue {
					ready = true
				}
			}
			if !ready {
				return false, fmt.Errorf("node %s is not Ready", n.Name)
			}
			for _, taint := range n.Spec.Taints {
				if taint.Effect == corev1.TaintEffectNoSchedule {
					return false, fmt.Errorf("node %s has NoSchedule taint %+v", n.Name, taint)
				}
			}
		}
		for _, want := range []string{"cp1", "cp2", "cp3"} {
			if !seen[want] {
				return false, fmt.Errorf("missing expected node %q", want)
			}
		}
		if _, err := cs.CoreV1().ServiceAccounts("default").Get(ctx, "default", metav1.GetOptions{}); err != nil {
			return false, err
		}
		return true, nil
	})

	// Schedule a real pause pod and verify it reaches Running + Ready=True.
	podName := fmt.Sprintf("phoenix-smoke-%d", time.Now().UnixNano()%1_000_000)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      podName,
			Namespace: "default",
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name:  "pause",
					Image: pauseImage,
				},
			},
		},
	}
	if _, err := cs.CoreV1().Pods("default").Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create smoke pod: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.CoreV1().Pods("default").Delete(context.Background(), podName, metav1.DeleteOptions{})
	})

	waitUntil(t, 90*time.Second, "smoke pod Running and Ready", func() (bool, error) {
		p, err := cs.CoreV1().Pods("default").Get(ctx, podName, metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		if p.Status.Phase != corev1.PodRunning {
			return false, nil
		}
		for _, c := range p.Status.Conditions {
			if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
				return true, nil
			}
		}
		return false, nil
	})
}

func Test05_EncryptionAtRestInEtcd(t *testing.T) {
	topo := loadTopology(t)
	cs, _ := newClientset(t)
	ctx := context.Background()

	secretName := fmt.Sprintf("phoenix-enc-%d", time.Now().UnixNano()%1_000_000)
	secretVal := "ledger-plaintext-canary-98421"
	_, err := cs.CoreV1().Secrets("default").Create(ctx, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: "default",
		},
		StringData: map[string]string{
			"token": secretVal,
		},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("create secret: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.CoreV1().Secrets("default").Delete(context.Background(), secretName, metav1.DeleteOptions{})
	})

	// Read raw value from etcd and base64-encode it so binary bytes survive shell transport cleanly.
	etcdKey := fmt.Sprintf("/registry/secrets/default/%s", secretName)
	readCmd := fmt.Sprintf(
		"ETCDCTL_API=3 /usr/local/bin/etcdctl --endpoints=https://%s:2379 --cacert=/etc/kubernetes/pki/etcd-ca.crt --cert=/etc/kubernetes/pki/apiserver-etcd-client.crt --key=/etc/kubernetes/pki/apiserver-etcd-client.key get %s --print-value-only | tr -cd '[:print:]'",
		topo.cp1IP, etcdKey,
	)
	printable := limaShell(t, topo.cp1VM, readCmd)
	if !strings.HasPrefix(printable, "k8s:enc:aescbc:v1:") {
		t.Fatalf("expected etcd secret value to start with \"k8s:enc:aescbc:v1:\", got prefix %q", printable[:min(len(printable), 40)])
	}
	if strings.Contains(printable, secretVal) {
		t.Fatalf("expected plaintext secret value %q NOT to appear in raw etcd record", secretVal)
	}
}

func Test06_ControlPlaneFailoverTolerance(t *testing.T) {
	topo := loadTopology(t)
	cs, _ := newClientset(t)
	ctx := context.Background()

	// Always restore cp3 even if an assertion fails mid-test.
	t.Cleanup(func() {
		_ = exec.Command("limactl", "shell", topo.cp3VM, "--", "sudo", "systemctl", "start", "etcd", "kube-apiserver").Run()
	})

	// Stop etcd and kube-apiserver on cp3 (2/3 quorum remains on cp1 + cp2).
	limaShell(t, topo.cp3VM, "systemctl stop kube-apiserver etcd")

	cmName := fmt.Sprintf("phoenix-quorum-%d", time.Now().UnixNano()%1_000_000)
	waitUntil(t, 30*time.Second, "create ConfigMap with cp3 stopped", func() (bool, error) {
		_, err := cs.CoreV1().ConfigMaps("default").Create(ctx, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: cmName, Namespace: "default"},
			Data:       map[string]string{"quorum": "survived"},
		}, metav1.CreateOptions{})
		return err == nil, err
	})
	t.Cleanup(func() {
		_ = cs.CoreV1().ConfigMaps("default").Delete(context.Background(), cmName, metav1.DeleteOptions{})
	})

	got, err := cs.CoreV1().ConfigMaps("default").Get(ctx, cmName, metav1.GetOptions{})
	if err != nil || got.Data["quorum"] != "survived" {
		t.Fatalf("expected ConfigMap readable during cp3 outage, err=%v data=%+v", err, got)
	}

	// Restore cp3 and wait for 3/3 etcd health and cp3 apiserver readiness.
	limaShell(t, topo.cp3VM, "systemctl start etcd kube-apiserver")

	endpoints := fmt.Sprintf("https://%s:2379,https://%s:2379,https://%s:2379", topo.cp1IP, topo.cp2IP, topo.cp3IP)
	waitUntil(t, 45*time.Second, "cp3 rejoins etcd and kube-apiserver", func() (bool, error) {
		cmd := exec.Command("limactl", "shell", topo.cp1VM, "--", "sudo", "bash", "-c",
			fmt.Sprintf("ETCDCTL_API=3 /usr/local/bin/etcdctl --endpoints=%s --cacert=/etc/kubernetes/pki/etcd-ca.crt --cert=/etc/kubernetes/pki/apiserver-etcd-client.crt --key=/etc/kubernetes/pki/apiserver-etcd-client.key endpoint health && curl -fsS --cacert /etc/kubernetes/pki/ca.crt --cert /etc/kubernetes/pki/apiserver-kubelet-client.crt --key /etc/kubernetes/pki/apiserver-kubelet-client.key https://%s:6443/readyz", endpoints, topo.cp3IP))
		out, err := cmd.CombinedOutput()
		if err != nil {
			return false, nil
		}
		return strings.Contains(string(out), fmt.Sprintf("https://%s:2379 is healthy", topo.cp3IP)) && strings.Contains(string(out), "ok"), nil
	})
}
