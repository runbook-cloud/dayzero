package rollout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/retry"
)

// ReleaseVersionAnnotation records the active rollout version on the Deployment.
const ReleaseVersionAnnotation = "platform.ledger.example/release-version"

// Plan defines a wave-based multi-cluster rollout.
type Plan struct {
	Namespace      string `json:"namespace"`
	Deployment     string `json:"deployment"`
	Image          string `json:"image"`
	Replicas       int32  `json:"replicas"`
	ReleaseVersion string `json:"release_version"`
	Waves          []Wave `json:"waves"`
}

// Wave groups clusters updated together behind one health gate.
type Wave struct {
	Name     string   `json:"name"`
	Clusters []string `json:"clusters"`
}

// Report is the structured JSON result printed by wren-rollout.
type Report struct {
	Status         string       `json:"status"`
	ReleaseVersion string       `json:"release_version"`
	RolledBack     bool         `json:"rolled_back"`
	Waves          []WaveReport `json:"waves"`
}

// WaveReport records the timing and per-cluster results for one wave.
type WaveReport struct {
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	StartedAt   string          `json:"started_at"`
	CompletedAt string          `json:"completed_at"`
	Clusters    []ClusterReport `json:"clusters"`
}

// ClusterReport records the outcome for a single cluster in a wave.
type ClusterReport struct {
	Name            string `json:"name"`
	Status          string `json:"status"`
	PreviousVersion string `json:"previous_version,omitempty"`
	CurrentVersion  string `json:"current_version,omitempty"`
	Error           string `json:"error,omitempty"`
}

// ClusterClient abstracts the Kubernetes API operations needed per cluster.
type ClusterClient interface {
	Readyz(ctx context.Context) error
	EnsureNamespace(ctx context.Context, ns string) error
	GetDeployment(ctx context.Context, ns, name string) (*appsv1.Deployment, error)
	CreateDeployment(ctx context.Context, ns string, dep *appsv1.Deployment) (*appsv1.Deployment, error)
	UpdateDeployment(ctx context.Context, ns string, dep *appsv1.Deployment) (*appsv1.Deployment, error)
	DeleteDeployment(ctx context.Context, ns, name string) error
}

// ClientFactory builds a ClusterClient for a named kubeconfig context.
type ClientFactory func(contextName string) (ClusterClient, error)

// Options controls wave timing and rollback behavior.
type Options struct {
	WaveTimeout       time.Duration
	PollInterval      time.Duration
	RollbackOnFailure bool
}

type deploymentSnapshot struct {
	cluster        string
	existed        bool
	image          string
	replicas       int32
	releaseVersion string
}

// LoadPlan parses and validates a JSON rollout plan file.
func LoadPlan(path string) (Plan, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Plan{}, fmt.Errorf("read plan %q: %w", path, err)
	}
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return Plan{}, fmt.Errorf("parse plan JSON: %w", err)
	}
	if p.Namespace == "" || p.Deployment == "" || p.Image == "" || p.ReleaseVersion == "" {
		return Plan{}, errors.New("plan requires namespace, deployment, image, and release_version")
	}
	if p.Replicas <= 0 {
		return Plan{}, errors.New("plan replicas must be > 0")
	}
	if len(p.Waves) == 0 {
		return Plan{}, errors.New("plan must define at least one wave")
	}
	seen := make(map[string]bool)
	for i, w := range p.Waves {
		if w.Name == "" {
			return Plan{}, fmt.Errorf("wave %d missing name", i)
		}
		if len(w.Clusters) == 0 {
			return Plan{}, fmt.Errorf("wave %q must include at least one cluster", w.Name)
		}
		for _, c := range w.Clusters {
			if c == "" {
				return Plan{}, fmt.Errorf("wave %q contains empty cluster name", w.Name)
			}
			if seen[c] {
				return Plan{}, fmt.Errorf("cluster %q appears in multiple waves", c)
			}
			seen[c] = true
		}
	}
	return p, nil
}

// LoadKubeconfigClients validates all plan contexts in kubeconfigPath and returns a ClientFactory.
func LoadKubeconfigClients(kubeconfigPath string, plan Plan) (ClientFactory, error) {
	rawCfg, err := clientcmd.LoadFromFile(kubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig %q: %w", kubeconfigPath, err)
	}
	for _, w := range plan.Waves {
		for _, ctxName := range w.Clusters {
			if _, ok := rawCfg.Contexts[ctxName]; !ok {
				return nil, fmt.Errorf("context %q from wave %q not found in kubeconfig", ctxName, w.Name)
			}
		}
	}

	factory := func(contextName string) (ClusterClient, error) {
		cc := clientcmd.NewNonInteractiveClientConfig(*rawCfg, contextName, &clientcmd.ConfigOverrides{}, nil)
		restCfg, err := cc.ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("build client config for %q: %w", contextName, err)
		}
		restCfg.Timeout = 10 * time.Second
		cs, err := kubernetes.NewForConfig(restCfg)
		if err != nil {
			return nil, fmt.Errorf("create clientset for %q: %w", contextName, err)
		}
		return &k8sClusterClient{cs: cs}, nil
	}
	return factory, nil
}

type k8sClusterClient struct {
	cs *kubernetes.Clientset
}

func (k *k8sClusterClient) Readyz(ctx context.Context) error {
	_, err := k.cs.RESTClient().Get().AbsPath("/readyz").DoRaw(ctx)
	return err
}

func (k *k8sClusterClient) EnsureNamespace(ctx context.Context, ns string) error {
	_, err := k.cs.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	_, err = k.cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: ns},
	}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

func (k *k8sClusterClient) GetDeployment(ctx context.Context, ns, name string) (*appsv1.Deployment, error) {
	return k.cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
}

func (k *k8sClusterClient) CreateDeployment(ctx context.Context, ns string, dep *appsv1.Deployment) (*appsv1.Deployment, error) {
	return k.cs.AppsV1().Deployments(ns).Create(ctx, dep, metav1.CreateOptions{})
}

func (k *k8sClusterClient) UpdateDeployment(ctx context.Context, ns string, dep *appsv1.Deployment) (*appsv1.Deployment, error) {
	return k.cs.AppsV1().Deployments(ns).Update(ctx, dep, metav1.UpdateOptions{})
}

func (k *k8sClusterClient) DeleteDeployment(ctx context.Context, ns, name string) error {
	err := k.cs.AppsV1().Deployments(ns).Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// Execute runs the rollout plan wave by wave, halting and optionally rolling back on failure.
func Execute(ctx context.Context, plan Plan, factory ClientFactory, opts Options) (Report, error) {
	report := Report{
		Status:         "succeeded",
		ReleaseVersion: plan.ReleaseVersion,
		Waves:          make([]WaveReport, 0, len(plan.Waves)),
	}

	var appliedSnapshots []deploymentSnapshot
	clients := make(map[string]ClusterClient)

	for _, wave := range plan.Waves {
		waveStart := time.Now().UTC()
		wRep := WaveReport{
			Name:      wave.Name,
			Status:    "succeeded",
			StartedAt: waveStart.Format(time.RFC3339Nano),
			Clusters:  make([]ClusterReport, len(wave.Clusters)),
		}

		waveSnapshots := make([]*deploymentSnapshot, len(wave.Clusters))
		var mu sync.Mutex
		var wg sync.WaitGroup
		waveFailed := false

		for idx, clusterName := range wave.Clusters {
			wg.Add(1)
			go func(i int, cName string) {
				defer wg.Done()
				cl, err := factory(cName)
				if err != nil {
					mu.Lock()
					wRep.Clusters[i] = ClusterReport{Name: cName, Status: "failed", Error: err.Error()}
					waveFailed = true
					mu.Unlock()
					return
				}
				mu.Lock()
				clients[cName] = cl
				mu.Unlock()

				snap, cRep, err := applyAndWaitCluster(ctx, cl, cName, plan, opts)
				mu.Lock()
				if snap != nil {
					waveSnapshots[i] = snap
				}
				wRep.Clusters[i] = cRep
				if err != nil {
					waveFailed = true
				}
				mu.Unlock()
			}(idx, clusterName)
		}
		wg.Wait()

		for _, snap := range waveSnapshots {
			if snap != nil {
				appliedSnapshots = append(appliedSnapshots, *snap)
			}
		}

		wRep.CompletedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if waveFailed {
			wRep.Status = "failed"
			report.Waves = append(report.Waves, wRep)
			if opts.RollbackOnFailure {
				rollbackClusters(ctx, appliedSnapshots, clients, plan, opts)
				report.Status = "rolled_back"
				report.RolledBack = true
			} else {
				report.Status = "failed"
			}
			return report, fmt.Errorf("wave %q failed", wave.Name)
		}
		report.Waves = append(report.Waves, wRep)
	}

	return report, nil
}

func applyAndWaitCluster(ctx context.Context, cl ClusterClient, clusterName string, plan Plan, opts Options) (*deploymentSnapshot, ClusterReport, error) {
	waveCtx, cancel := context.WithTimeout(ctx, opts.WaveTimeout)
	defer cancel()

	cRep := ClusterReport{Name: clusterName, Status: "succeeded"}

	if err := cl.Readyz(waveCtx); err != nil {
		cRep.Status = "failed"
		cRep.Error = fmt.Sprintf("cluster /readyz failed: %v", err)
		return nil, cRep, err
	}
	if err := cl.EnsureNamespace(waveCtx, plan.Namespace); err != nil {
		cRep.Status = "failed"
		cRep.Error = fmt.Sprintf("ensure namespace: %v", err)
		return nil, cRep, err
	}

	snap := &deploymentSnapshot{cluster: clusterName}
	existing, err := cl.GetDeployment(waveCtx, plan.Namespace, plan.Deployment)
	if err != nil && !apierrors.IsNotFound(err) {
		cRep.Status = "failed"
		cRep.Error = fmt.Sprintf("get deployment: %v", err)
		return nil, cRep, err
	}

	if err == nil && existing != nil {
		snap.existed = true
		if existing.Spec.Replicas != nil {
			snap.replicas = *existing.Spec.Replicas
		}
		if len(existing.Spec.Template.Spec.Containers) > 0 {
			snap.image = existing.Spec.Template.Spec.Containers[0].Image
		}
		if existing.Annotations != nil {
			snap.releaseVersion = existing.Annotations[ReleaseVersionAnnotation]
		}
		cRep.PreviousVersion = snap.releaseVersion

		alreadyDesired := snap.replicas == plan.Replicas &&
			snap.image == plan.Image &&
			snap.releaseVersion == plan.ReleaseVersion
		if !alreadyDesired {
			updateErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
				latest, getErr := cl.GetDeployment(waveCtx, plan.Namespace, plan.Deployment)
				if getErr != nil {
					return getErr
				}
				updated := latest.DeepCopy()
				if updated.Annotations == nil {
					updated.Annotations = make(map[string]string)
				}
				updated.Annotations[ReleaseVersionAnnotation] = plan.ReleaseVersion
				replicas := plan.Replicas
				updated.Spec.Replicas = &replicas
				if updated.Spec.Template.Annotations == nil {
					updated.Spec.Template.Annotations = make(map[string]string)
				}
				updated.Spec.Template.Annotations[ReleaseVersionAnnotation] = plan.ReleaseVersion
				if len(updated.Spec.Template.Spec.Containers) == 0 {
					updated.Spec.Template.Spec.Containers = []corev1.Container{{Name: "app", Image: plan.Image}}
				} else {
					updated.Spec.Template.Spec.Containers[0].Image = plan.Image
				}
				_, err := cl.UpdateDeployment(waveCtx, plan.Namespace, updated)
				return err
			})
			if updateErr != nil {
				cRep.Status = "failed"
				cRep.Error = fmt.Sprintf("update deployment: %v", updateErr)
				return snap, cRep, updateErr
			}
		}
	} else {
		dep := buildDeployment(plan.Namespace, plan.Deployment, plan.Image, plan.Replicas, plan.ReleaseVersion)
		if _, err := cl.CreateDeployment(waveCtx, plan.Namespace, dep); err != nil {
			cRep.Status = "failed"
			cRep.Error = fmt.Sprintf("create deployment: %v", err)
			return snap, cRep, err
		}
	}

	if err := waitDeploymentReady(waveCtx, cl, plan.Namespace, plan.Deployment, plan.Replicas, opts.PollInterval); err != nil {
		cRep.Status = "failed"
		cRep.Error = err.Error()
		return snap, cRep, err
	}
	cRep.CurrentVersion = plan.ReleaseVersion
	return snap, cRep, nil
}

func rollbackClusters(ctx context.Context, snaps []deploymentSnapshot, clients map[string]ClusterClient, plan Plan, opts Options) {
	for i := len(snaps) - 1; i >= 0; i-- {
		snap := snaps[i]
		cl, ok := clients[snap.cluster]
		if !ok {
			continue
		}
		rbCtx, cancel := context.WithTimeout(ctx, opts.WaveTimeout)
		if !snap.existed {
			_ = cl.DeleteDeployment(rbCtx, plan.Namespace, plan.Deployment)
			cancel()
			continue
		}
		rbErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			existing, getErr := cl.GetDeployment(rbCtx, plan.Namespace, plan.Deployment)
			if getErr != nil {
				return getErr
			}
			restored := existing.DeepCopy()
			if restored.Annotations == nil {
				restored.Annotations = make(map[string]string)
			}
			restored.Annotations[ReleaseVersionAnnotation] = snap.releaseVersion
			replicas := snap.replicas
			restored.Spec.Replicas = &replicas
			if restored.Spec.Template.Annotations == nil {
				restored.Spec.Template.Annotations = make(map[string]string)
			}
			restored.Spec.Template.Annotations[ReleaseVersionAnnotation] = snap.releaseVersion
			if len(restored.Spec.Template.Spec.Containers) > 0 {
				restored.Spec.Template.Spec.Containers[0].Image = snap.image
			}
			_, err := cl.UpdateDeployment(rbCtx, plan.Namespace, restored)
			return err
		})
		if rbErr == nil {
			_ = waitDeploymentReady(rbCtx, cl, plan.Namespace, plan.Deployment, snap.replicas, opts.PollInterval)
		}
		cancel()
	}
}

func buildDeployment(ns, name, image string, replicas int32, releaseVersion string) *appsv1.Deployment {
	r := replicas
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels: map[string]string{
				"app": name,
			},
			Annotations: map[string]string{
				ReleaseVersionAnnotation: releaseVersion,
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &r,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": name},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": name},
					Annotations: map[string]string{
						ReleaseVersionAnnotation: releaseVersion,
					},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "app",
							Image: image,
						},
					},
				},
			},
		},
	}
}

func waitDeploymentReady(ctx context.Context, cl ClusterClient, ns, name string, wantReplicas int32, pollInterval time.Duration) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		dep, err := cl.GetDeployment(ctx, ns, name)
		if err == nil && dep != nil {
			if dep.Status.ObservedGeneration >= dep.Generation &&
				dep.Status.UpdatedReplicas == wantReplicas &&
				dep.Status.AvailableReplicas == wantReplicas &&
				dep.Status.UnavailableReplicas == 0 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("deployment %s/%s did not become ready before timeout: %w", ns, name, ctx.Err())
		case <-ticker.C:
		}
	}
}
