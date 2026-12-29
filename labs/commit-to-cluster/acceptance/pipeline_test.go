package acceptance

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const cosignImage = "ghcr.io/sigstore/cosign/cosign:v3.1.7@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d"

func stateDir(t *testing.T) string {
	t.Helper()
	sd := os.Getenv("DAYZERO_STATE_DIR")
	if sd == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	return sd
}

func readRegistryEnv(t *testing.T) map[string]string {
	t.Helper()
	f, err := os.Open(filepath.Join(stateDir(t), "registry.env"))
	if err != nil {
		t.Fatalf("open registry.env: %v", err)
	}
	defer func() { _ = f.Close() }()
	vals := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if k, v, ok := strings.Cut(line, "="); ok {
			vals[k] = v
		}
	}
	return vals
}

func newClientset(t *testing.T) *kubernetes.Clientset {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	cfg, err := clientcmd.BuildConfigFromFlags("", kc)
	if err != nil {
		t.Fatalf("build kubeconfig: %v", err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("new clientset: %v", err)
	}
	return cs
}

func Test01_SBOMAndScanArtifactsGenerated(t *testing.T) {
	artifacts := filepath.Join(stateDir(t), "artifacts")

	sbomBytes, err := os.ReadFile(filepath.Join(artifacts, "sbom.cdx.json"))
	if err != nil {
		t.Fatalf("read sbom.cdx.json: %v", err)
	}
	var sbom map[string]interface{}
	if err := json.Unmarshal(sbomBytes, &sbom); err != nil {
		t.Fatalf("parse sbom.cdx.json: %v", err)
	}
	if sbom["bomFormat"] != "CycloneDX" {
		t.Fatalf("expected bomFormat CycloneDX, got %v", sbom["bomFormat"])
	}

	scanBytes, err := os.ReadFile(filepath.Join(artifacts, "trivy-scan.json"))
	if err != nil {
		t.Fatalf("read trivy-scan.json: %v", err)
	}
	var scan map[string]interface{}
	if err := json.Unmarshal(scanBytes, &scan); err != nil {
		t.Fatalf("parse trivy-scan.json: %v", err)
	}
	if _, ok := scan["ArtifactName"]; !ok {
		t.Fatalf("trivy-scan.json missing ArtifactName field")
	}
}

func Test02_SignedImageVerifiedAndDeployed(t *testing.T) {
	cs := newClientset(t)
	reg := readRegistryEnv(t)
	ctx := context.Background()

	dep, err := cs.AppsV1().Deployments("phoenix").Get(ctx, "phoenix-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get deployment/phoenix-api: %v", err)
	}
	if dep.Status.ReadyReplicas < 1 {
		t.Fatalf("expected phoenix-api ReadyReplicas >= 1, got %d", dep.Status.ReadyReplicas)
	}
	if len(dep.Spec.Template.Spec.Containers) == 0 {
		t.Fatal("phoenix-api has no containers")
	}
	img := dep.Spec.Template.Spec.Containers[0].Image
	prefix := reg["REG_CLUSTER_ADDR"] + "/"
	if !strings.HasPrefix(img, prefix) || !strings.Contains(img, "@sha256:") {
		t.Fatalf("expected immutable digest image under %s, got %q", prefix, img)
	}

	pubBytes, err := os.ReadFile(filepath.Join(stateDir(t), "keys", "cosign.pub"))
	if err != nil {
		t.Fatalf("read cosign.pub: %v", err)
	}

	cmd := exec.Command("docker", "run", "--rm", "--network", "kind",
		"-e", "COSIGN_PUBLIC_KEY="+string(pubBytes),
		cosignImage,
		"verify", "--key", "env://COSIGN_PUBLIC_KEY",
		"--insecure-ignore-tlog",
		"--new-bundle-format=false",
		"--allow-http-registry",
		"--allow-insecure-registry",
		img,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cosign verify failed for %s: %v\n%s", img, err, string(out))
	}
}

func Test03_KyvernoRejectsUnsignedImage(t *testing.T) {
	cs := newClientset(t)
	reg := readRegistryEnv(t)
	ctx := context.Background()

	// Tag and push an unsigned image into the local registry.
	srcTag := reg["REG_HOST_ADDR"] + "/phoenix-api:v1"
	unsignedHostTag := reg["REG_HOST_ADDR"] + "/phoenix-unsigned:v1"
	unsignedClusterRef := reg["REG_CLUSTER_ADDR"] + "/phoenix-unsigned:v1"

	if out, err := exec.Command("docker", "tag", srcTag, unsignedHostTag).CombinedOutput(); err != nil {
		t.Fatalf("docker tag unsigned image: %v (%s)", err, string(out))
	}
	if out, err := exec.Command("docker", "push", "-q", unsignedHostTag).CombinedOutput(); err != nil {
		t.Fatalf("docker push unsigned image: %v (%s)", err, string(out))
	}

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "accept-unsigned-probe",
			Namespace: "phoenix",
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name:  "api",
					Image: unsignedClusterRef,
				},
			},
		},
	}

	created, err := cs.CoreV1().Pods("phoenix").Create(ctx, pod, metav1.CreateOptions{})
	if err == nil {
		_ = cs.CoreV1().Pods("phoenix").Delete(ctx, created.Name, metav1.DeleteOptions{})
		t.Fatalf("expected Kyverno verifyImages policy to REJECT unsigned image %s, but pod creation succeeded", unsignedClusterRef)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "verify") && !strings.Contains(strings.ToLower(err.Error()), "signature") && !strings.Contains(strings.ToLower(err.Error()), "kyverno") {
		t.Fatalf("expected Kyverno image verification denial error, got: %v", fmt.Errorf("%w", err))
	}
}
