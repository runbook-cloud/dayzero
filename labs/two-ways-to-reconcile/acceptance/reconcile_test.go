package acceptance

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func kubeconfigPath(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set")
	}
	return kc
}

func readPortsEnv(t *testing.T) map[string]string {
	t.Helper()
	stateDir := os.Getenv("DAYZERO_STATE_DIR")
	if stateDir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	f, err := os.Open(filepath.Join(stateDir, "ports.env"))
	if err != nil {
		t.Fatalf("open ports.env: %v", err)
	}
	defer f.Close()

	out := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read ports.env: %v", err)
	}
	return out
}

func kubectl(t *testing.T, args ...string) (string, error) {
	t.Helper()
	full := append([]string{"--kubeconfig", kubeconfigPath(t)}, args...)
	cmd := exec.Command("kubectl", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("kubectl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func runCmd(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func waitUntil(t *testing.T, timeout, interval time.Duration, desc string, fn func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastMsg string
	for time.Now().Before(deadline) {
		ok, msg := fn()
		if ok {
			return
		}
		lastMsg = msg
		time.Sleep(interval)
	}
	t.Fatalf("timed out waiting for %s (last state: %s)", desc, lastMsg)
}

type deploymentInfo struct {
	Generation    int64
	Replicas      int32
	ReadyReplicas int32
	AppVersion    string
}

func getDeploymentInfo(t *testing.T, ns, name string) (deploymentInfo, error) {
	t.Helper()
	raw, err := kubectl(t, "-n", ns, "get", "deployment", name, "-o", "json")
	if err != nil {
		return deploymentInfo{}, err
	}
	var doc struct {
		Metadata struct {
			Generation int64 `json:"generation"`
		} `json:"metadata"`
		Spec struct {
			Replicas *int32 `json:"replicas"`
			Template struct {
				Spec struct {
					Containers []struct {
						Env []struct {
							Name  string `json:"name"`
							Value string `json:"value"`
						} `json:"env"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
		Status struct {
			ReadyReplicas int32 `json:"readyReplicas"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return deploymentInfo{}, err
	}
	var reps int32 = 1
	if doc.Spec.Replicas != nil {
		reps = *doc.Spec.Replicas
	}
	var appVer string
	for _, c := range doc.Spec.Template.Spec.Containers {
		for _, e := range c.Env {
			if e.Name == "APP_VERSION" {
				appVer = e.Value
			}
		}
	}
	return deploymentInfo{
		Generation:    doc.Metadata.Generation,
		Replicas:      reps,
		ReadyReplicas: doc.Status.ReadyReplicas,
		AppVersion:    appVer,
	}, nil
}

func checkArgoApp(t *testing.T) (syncStatus, healthStatus, revision string, prune, selfHeal bool, err error) {
	t.Helper()
	raw, err := kubectl(t, "-n", "argocd", "get", "application.argoproj.io", "phoenix-argocd", "-o", "json")
	if err != nil {
		return "", "", "", false, false, err
	}
	var doc struct {
		Spec struct {
			SyncPolicy *struct {
				Automated *struct {
					Prune    bool `json:"prune"`
					SelfHeal bool `json:"selfHeal"`
				} `json:"automated"`
			} `json:"syncPolicy"`
		} `json:"spec"`
		Status struct {
			Sync struct {
				Status   string `json:"status"`
				Revision string `json:"revision"`
			} `json:"sync"`
			Health struct {
				Status string `json:"status"`
			} `json:"health"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return "", "", "", false, false, err
	}
	if doc.Spec.SyncPolicy != nil && doc.Spec.SyncPolicy.Automated != nil {
		prune = doc.Spec.SyncPolicy.Automated.Prune
		selfHeal = doc.Spec.SyncPolicy.Automated.SelfHeal
	}
	return doc.Status.Sync.Status, doc.Status.Health.Status, doc.Status.Sync.Revision, prune, selfHeal, nil
}

func checkFluxKustomization(t *testing.T) (ready bool, revision string, prune, suspended bool, msg string, err error) {
	t.Helper()
	raw, err := kubectl(t, "-n", "flux-system", "get", "kustomization.kustomize.toolkit.fluxcd.io", "phoenix-flux", "-o", "json")
	if err != nil {
		return false, "", false, false, "", err
	}
	var doc struct {
		Spec struct {
			Prune   bool `json:"prune"`
			Suspend bool `json:"suspend"`
		} `json:"spec"`
		Status struct {
			LastAppliedRevision string `json:"lastAppliedRevision"`
			Conditions          []struct {
				Type    string `json:"type"`
				Status  string `json:"status"`
				Message string `json:"message"`
			} `json:"conditions"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return false, "", false, false, "", err
	}
	for _, c := range doc.Status.Conditions {
		if c.Type == "Ready" {
			ready = (c.Status == "True")
			msg = c.Message
		}
	}
	return ready, doc.Status.LastAppliedRevision, doc.Spec.Prune, doc.Spec.Suspend, msg, nil
}

func checkFluxGitRepo(t *testing.T) (ready bool, msg string, err error) {
	t.Helper()
	raw, err := kubectl(t, "-n", "flux-system", "get", "gitrepository.source.toolkit.fluxcd.io", "phoenix-gitops", "-o", "json")
	if err != nil {
		return false, "", err
	}
	var doc struct {
		Status struct {
			Conditions []struct {
				Type    string `json:"type"`
				Status  string `json:"status"`
				Message string `json:"message"`
			} `json:"conditions"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return false, "", err
	}
	for _, c := range doc.Status.Conditions {
		if c.Type == "Ready" {
			return c.Status == "True", c.Message, nil
		}
	}
	return false, "no Ready condition", nil
}

func Test01_BothReconcilersSyncedAndHealthy(t *testing.T) {
	waitUntil(t, 120*time.Second, 3*time.Second, "Argo CD Application phoenix-argocd Synced and Healthy", func() (bool, string) {
		syncSt, healthSt, rev, prune, selfHeal, err := checkArgoApp(t)
		if err != nil {
			return false, err.Error()
		}
		if !prune || !selfHeal {
			return false, fmt.Sprintf("automated syncPolicy incomplete: prune=%v selfHeal=%v", prune, selfHeal)
		}
		if syncSt != "Synced" || healthSt != "Healthy" || rev == "" {
			return false, fmt.Sprintf("sync=%q health=%q rev=%q", syncSt, healthSt, rev)
		}
		return true, ""
	})

	waitUntil(t, 120*time.Second, 3*time.Second, "Flux GitRepository and Kustomization Ready", func() (bool, string) {
		gitReady, gitMsg, err := checkFluxGitRepo(t)
		if err != nil {
			return false, err.Error()
		}
		if !gitReady {
			return false, fmt.Sprintf("GitRepository not ready: %s", gitMsg)
		}
		kReady, rev, prune, suspended, kMsg, err := checkFluxKustomization(t)
		if err != nil {
			return false, err.Error()
		}
		if !prune || suspended {
			return false, fmt.Sprintf("Kustomization config invalid: prune=%v suspend=%v", prune, suspended)
		}
		if !kReady || rev == "" {
			return false, fmt.Sprintf("Kustomization not ready: %s (rev=%q)", kMsg, rev)
		}
		return true, ""
	})

	for _, ns := range []string{"phoenix-argocd", "phoenix-flux"} {
		waitUntil(t, 90*time.Second, 2*time.Second, fmt.Sprintf("%s/phoenix-checkout ready at v1", ns), func() (bool, string) {
			info, err := getDeploymentInfo(t, ns, "phoenix-checkout")
			if err != nil {
				return false, err.Error()
			}
			if info.Replicas != 1 || info.ReadyReplicas < 1 || info.AppVersion != "v1" {
				return false, fmt.Sprintf("replicas=%d ready=%d APP_VERSION=%q", info.Replicas, info.ReadyReplicas, info.AppVersion)
			}
			return true, ""
		})
	}
}

func Test02_BothReconcilersSelfHealManualDrift(t *testing.T) {
	beforeGen := make(map[string]int64, 2)
	for _, ns := range []string{"phoenix-argocd", "phoenix-flux"} {
		info, err := getDeploymentInfo(t, ns, "phoenix-checkout")
		if err != nil {
			t.Fatalf("get %s/phoenix-checkout before drift: %v", ns, err)
		}
		beforeGen[ns] = info.Generation

		if _, err := kubectl(t, "-n", ns, "scale", "deployment/phoenix-checkout", "--replicas=3"); err != nil {
			t.Fatalf("scale %s/phoenix-checkout to 3: %v", ns, err)
		}
	}

	for _, ns := range []string{"phoenix-argocd", "phoenix-flux"} {
		targetGen := beforeGen[ns] + 2
		waitUntil(t, 90*time.Second, 2*time.Second, fmt.Sprintf("%s/phoenix-checkout self-healed to 1 replica", ns), func() (bool, string) {
			info, err := getDeploymentInfo(t, ns, "phoenix-checkout")
			if err != nil {
				return false, err.Error()
			}
			if info.Generation < targetGen {
				return false, fmt.Sprintf("generation=%d (want >=%d) replicas=%d", info.Generation, targetGen, info.Replicas)
			}
			if info.Replicas != 1 || info.ReadyReplicas != 1 {
				return false, fmt.Sprintf("replicas=%d ready=%d gen=%d", info.Replicas, info.ReadyReplicas, info.Generation)
			}
			return true, ""
		})
	}
}

func Test03_SingleGitCommitUpdatesBothReconcilers(t *testing.T) {
	ports := readPortsEnv(t)
	repoURL := ports["GIT_REPO_URL"]
	if repoURL == "" {
		t.Fatal("GIT_REPO_URL missing from ports.env")
	}

	tmpDir := t.TempDir()
	if _, err := runCmd(tmpDir, "git", "clone", repoURL, "repo"); err != nil {
		t.Fatalf("git clone: %v", err)
	}
	repoDir := filepath.Join(tmpDir, "repo")
	if _, err := runCmd(repoDir, "git", "config", "user.name", "Ledger Acceptance"); err != nil {
		t.Fatalf("git config user.name: %v", err)
	}
	if _, err := runCmd(repoDir, "git", "config", "user.email", "acceptance@ledger.example"); err != nil {
		t.Fatalf("git config user.email: %v", err)
	}

	depPath := filepath.Join(repoDir, "base", "deployment.yaml")
	origBytes, err := os.ReadFile(depPath)
	if err != nil {
		t.Fatalf("read base/deployment.yaml: %v", err)
	}
	updated := strings.Replace(string(origBytes), `value: "v1"`, `value: "v2"`, 1)
	if updated == string(origBytes) {
		t.Fatal("base/deployment.yaml did not contain APP_VERSION value \"v1\"")
	}
	if err := os.WriteFile(depPath, []byte(updated), 0o600); err != nil {
		t.Fatalf("write base/deployment.yaml: %v", err)
	}
	if _, err := runCmd(repoDir, "git", "add", "base/deployment.yaml"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runCmd(repoDir, "git", "commit", "-m", "Bump phoenix-checkout APP_VERSION to v2"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	if _, err := runCmd(repoDir, "git", "push", "origin", "main"); err != nil {
		t.Fatalf("git push v2: %v", err)
	}
	commitSHA, err := runCmd(repoDir, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v", err)
	}

	// Restore v1 after test finishes so repeated make check runs start cleanly.
	t.Cleanup(func() {
		_ = os.WriteFile(depPath, origBytes, 0o600)
		_, _ = runCmd(repoDir, "git", "add", "base/deployment.yaml")
		_, _ = runCmd(repoDir, "git", "commit", "-m", "Restore phoenix-checkout APP_VERSION to v1")
		_, _ = runCmd(repoDir, "git", "push", "origin", "main")
	})

	waitUntil(t, 120*time.Second, 3*time.Second, "Argo CD synced to commit "+commitSHA[:8], func() (bool, string) {
		syncSt, healthSt, rev, _, _, err := checkArgoApp(t)
		if err != nil {
			return false, err.Error()
		}
		if rev != commitSHA || syncSt != "Synced" || healthSt != "Healthy" {
			return false, fmt.Sprintf("sync=%q health=%q rev=%q want=%q", syncSt, healthSt, rev, commitSHA)
		}
		info, err := getDeploymentInfo(t, "phoenix-argocd", "phoenix-checkout")
		if err != nil {
			return false, err.Error()
		}
		if info.AppVersion != "v2" || info.ReadyReplicas < 1 {
			return false, fmt.Sprintf("APP_VERSION=%q ready=%s", info.AppVersion, strconv.Itoa(int(info.ReadyReplicas)))
		}
		return true, ""
	})

	waitUntil(t, 120*time.Second, 3*time.Second, "Flux synced to commit "+commitSHA[:8], func() (bool, string) {
		ready, rev, _, _, msg, err := checkFluxKustomization(t)
		if err != nil {
			return false, err.Error()
		}
		if !ready || !strings.Contains(rev, commitSHA) {
			return false, fmt.Sprintf("ready=%v rev=%q want=%q msg=%q", ready, rev, commitSHA, msg)
		}
		info, err := getDeploymentInfo(t, "phoenix-flux", "phoenix-checkout")
		if err != nil {
			return false, err.Error()
		}
		if info.AppVersion != "v2" || info.ReadyReplicas < 1 {
			return false, fmt.Sprintf("APP_VERSION=%q ready=%s", info.AppVersion, strconv.Itoa(int(info.ReadyReplicas)))
		}
		return true, ""
	})
}
