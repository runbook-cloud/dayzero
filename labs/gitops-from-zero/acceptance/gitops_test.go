package acceptance_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

var (
	appProjectGVR = schema.GroupVersionResource{
		Group:    "argoproj.io",
		Version:  "v1alpha1",
		Resource: "appprojects",
	}
	applicationGVR = schema.GroupVersionResource{
		Group:    "argoproj.io",
		Version:  "v1alpha1",
		Resource: "applications",
	}
)

func requireKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=gitops-from-zero first")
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

func loadGitRepoURL(t *testing.T) string {
	t.Helper()
	stateDir := os.Getenv("DAYZERO_STATE_DIR")
	if stateDir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	f, err := os.Open(filepath.Join(stateDir, "ports.env"))
	if err != nil {
		t.Fatalf("open ports.env: %v", err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if ok && k == "GIT_REPO_URL" {
			return v
		}
	}
	t.Fatal("GIT_REPO_URL not found in ports.env")
	return ""
}

func newClients(t *testing.T) (*kubernetes.Clientset, dynamic.Interface) {
	t.Helper()
	kc := requireKubeconfig(t)
	restCfg, err := clientcmd.BuildConfigFromFlags("", kc)
	if err != nil {
		t.Fatalf("load kubeconfig: %v", err)
	}
	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create clientset: %v", err)
	}
	dyn, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("create dynamic client: %v", err)
	}
	return cs, dyn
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
		time.Sleep(2 * time.Second)
	}
	if lastErr != nil {
		t.Fatalf("timed out after %v waiting for %s (last error: %v)", timeout, desc, lastErr)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func triggerHardRefresh(t *testing.T, dyn dynamic.Interface, appName string) {
	t.Helper()
	ctx := context.Background()
	obj, err := dyn.Resource(applicationGVR).Namespace("argocd").Get(ctx, appName, metav1.GetOptions{})
	if err != nil {
		return
	}
	ann := obj.GetAnnotations()
	if ann == nil {
		ann = make(map[string]string)
	}
	ann["argocd.argoproj.io/refresh"] = "hard"
	obj.SetAnnotations(ann)
	_, _ = dyn.Resource(applicationGVR).Namespace("argocd").Update(ctx, obj, metav1.UpdateOptions{})
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Ledger Test",
		"GIT_AUTHOR_EMAIL=test@ledger.example",
		"GIT_COMMITTER_NAME=Ledger Test",
		"GIT_COMMITTER_EMAIL=test@ledger.example",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func cloneGitOpsRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	runGit(t, filepath.Dir(dir), "clone", loadGitRepoURL(t), dir)
	return dir
}

func Test01_AppProjectAndApplicationsSyncedHealthy(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	if _, err := dyn.Resource(appProjectGVR).Namespace("argocd").Get(ctx, "phoenix", metav1.GetOptions{}); err != nil {
		t.Fatalf("AppProject argocd/phoenix missing: %v", err)
	}

	for _, app := range []string{"phoenix-staging", "phoenix-prod"} {
		waitUntil(t, 60*time.Second, fmt.Sprintf("Application %s Synced+Healthy", app), func() (bool, error) {
			obj, err := dyn.Resource(applicationGVR).Namespace("argocd").Get(ctx, app, metav1.GetOptions{})
			if err != nil {
				return false, err
			}
			syncSt, _, _ := unstructured.NestedString(obj.Object, "status", "sync", "status")
			healthSt, _, _ := unstructured.NestedString(obj.Object, "status", "health", "status")
			return syncSt == "Synced" && healthSt == "Healthy", nil
		})
	}

	stgDep, err := cs.AppsV1().Deployments("phoenix-staging").Get(ctx, "phoenix-api", metav1.GetOptions{})
	if err != nil || stgDep.Spec.Replicas == nil || *stgDep.Spec.Replicas != 1 {
		t.Fatalf("expected phoenix-staging/phoenix-api replicas=1, err=%v dep=%+v", err, stgDep)
	}
	prodDep, err := cs.AppsV1().Deployments("phoenix-prod").Get(ctx, "phoenix-api", metav1.GetOptions{})
	if err != nil || prodDep.Spec.Replicas == nil || *prodDep.Spec.Replicas != 2 {
		t.Fatalf("expected phoenix-prod/phoenix-api replicas=2, err=%v dep=%+v", err, prodDep)
	}

	stgCM, err := cs.CoreV1().ConfigMaps("phoenix-staging").Get(ctx, "phoenix-api-config", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get phoenix-staging/phoenix-api-config: %v", err)
	}
	if stgCM.Data["APP_ENV"] != "staging" || stgCM.Data["RELEASE_VERSION"] != "v1.0.0" {
		t.Fatalf("unexpected staging ConfigMap data: %+v", stgCM.Data)
	}
	if stgCM.Annotations["argocd.argoproj.io/sync-wave"] != "-1" {
		t.Errorf("expected sync-wave \"-1\" annotation on phoenix-api-config, got %q", stgCM.Annotations["argocd.argoproj.io/sync-wave"])
	}
}

func Test02_SelfHealRevertsManualDrift(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	// Manually scale phoenix-staging/phoenix-api from 1 to 3 (drift).
	s, err := cs.AppsV1().Deployments("phoenix-staging").GetScale(ctx, "phoenix-api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get scale: %v", err)
	}
	s.Spec.Replicas = 3
	if _, err := cs.AppsV1().Deployments("phoenix-staging").UpdateScale(ctx, "phoenix-api", s, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("scale phoenix-staging/phoenix-api to 3: %v", err)
	}

	waitUntil(t, 45*time.Second, "Argo CD selfHeal reverts phoenix-staging replicas to 1", func() (bool, error) {
		triggerHardRefresh(t, dyn, "phoenix-staging")
		dep, err := cs.AppsV1().Deployments("phoenix-staging").Get(ctx, "phoenix-api", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		return dep.Spec.Replicas != nil && *dep.Spec.Replicas == 1, nil
	})
}

func Test03_GitCommitPromotesRelease(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	repoDir := cloneGitOpsRepo(t)
	kustPath := filepath.Join(repoDir, "overlays", "staging", "kustomization.yaml")
	raw, err := os.ReadFile(kustPath)
	if err != nil {
		t.Fatalf("read staging kustomization.yaml: %v", err)
	}
	updated := strings.Replace(string(raw), "v1.0.0", "v1.1.0", 1)
	if updated == string(raw) {
		t.Fatalf("did not find v1.0.0 in %s", kustPath)
	}
	if err := os.WriteFile(kustPath, []byte(updated), 0o600); err != nil {
		t.Fatalf("write staging kustomization.yaml: %v", err)
	}
	runGit(t, repoDir, "add", ".")
	runGit(t, repoDir, "commit", "-m", "Promote staging to v1.1.0")
	runGit(t, repoDir, "push", "origin", "main")

	waitUntil(t, 45*time.Second, "phoenix-staging ConfigMap converges to v1.1.0", func() (bool, error) {
		triggerHardRefresh(t, dyn, "phoenix-staging")
		cm, err := cs.CoreV1().ConfigMaps("phoenix-staging").Get(ctx, "phoenix-api-config", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		return cm.Data["RELEASE_VERSION"] == "v1.1.0", nil
	})

	prodCM, err := cs.CoreV1().ConfigMaps("phoenix-prod").Get(ctx, "phoenix-api-config", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get phoenix-prod ConfigMap: %v", err)
	}
	if prodCM.Data["RELEASE_VERSION"] != "v1.0.0" {
		t.Fatalf("expected phoenix-prod to remain at v1.0.0, got %q", prodCM.Data["RELEASE_VERSION"])
	}
}

func Test04_PruneRemovesDeletedResource(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	repoDir := cloneGitOpsRepo(t)
	tempCMPath := filepath.Join(repoDir, "overlays", "staging", "temp-flag.yaml")
	kustPath := filepath.Join(repoDir, "overlays", "staging", "kustomization.yaml")
	origKust, err := os.ReadFile(kustPath)
	if err != nil {
		t.Fatalf("read staging kustomization.yaml: %v", err)
	}

	tempCM := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: phoenix-temp-flag\ndata:\n  ENABLED: \"true\"\n"
	if err := os.WriteFile(tempCMPath, []byte(tempCM), 0o600); err != nil {
		t.Fatalf("write temp-flag.yaml: %v", err)
	}
	withTemp := strings.Replace(string(origKust), "- ../../base", "- ../../base\n  - temp-flag.yaml", 1)
	if err := os.WriteFile(kustPath, []byte(withTemp), 0o600); err != nil {
		t.Fatalf("update kustomization.yaml: %v", err)
	}
	runGit(t, repoDir, "add", ".")
	runGit(t, repoDir, "commit", "-m", "Add phoenix-temp-flag")
	runGit(t, repoDir, "push", "origin", "main")

	waitUntil(t, 45*time.Second, "phoenix-temp-flag created by Argo CD", func() (bool, error) {
		triggerHardRefresh(t, dyn, "phoenix-staging")
		_, err := cs.CoreV1().ConfigMaps("phoenix-staging").Get(ctx, "phoenix-temp-flag", metav1.GetOptions{})
		return err == nil, nil
	})

	// Remove temp-flag from Git and verify Argo CD prune deletes it from the cluster.
	_ = os.Remove(tempCMPath)
	if err := os.WriteFile(kustPath, origKust, 0o600); err != nil {
		t.Fatalf("restore kustomization.yaml: %v", err)
	}
	runGit(t, repoDir, "add", "-A")
	runGit(t, repoDir, "commit", "-m", "Remove phoenix-temp-flag")
	runGit(t, repoDir, "push", "origin", "main")

	waitUntil(t, 45*time.Second, "phoenix-temp-flag pruned by Argo CD", func() (bool, error) {
		triggerHardRefresh(t, dyn, "phoenix-staging")
		_, err := cs.CoreV1().ConfigMaps("phoenix-staging").Get(ctx, "phoenix-temp-flag", metav1.GetOptions{})
		return apierrors.IsNotFound(err), nil
	})
}

func Test05_GitRevertRollback(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	repoDir := cloneGitOpsRepo(t)
	sha := runGit(t, repoDir, "log", "--grep=Promote staging to v1.1.0", "-n", "1", "--format=%H")
	if sha == "" {
		t.Fatal("could not find v1.1.0 commit to revert")
	}
	runGit(t, repoDir, "revert", "--no-edit", sha)
	runGit(t, repoDir, "push", "origin", "main")

	waitUntil(t, 45*time.Second, "phoenix-staging rolled back to v1.0.0 via git revert", func() (bool, error) {
		triggerHardRefresh(t, dyn, "phoenix-staging")
		cm, err := cs.CoreV1().ConfigMaps("phoenix-staging").Get(ctx, "phoenix-api-config", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		return cm.Data["RELEASE_VERSION"] == "v1.0.0", nil
	})
}
