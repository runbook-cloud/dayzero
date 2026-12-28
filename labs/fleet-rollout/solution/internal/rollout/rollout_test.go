package rollout

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type fakeCluster struct {
	mu       sync.Mutex
	readyErr error
	dep      *appsv1.Deployment
	badImage string
}

func (f *fakeCluster) Readyz(context.Context) error { return f.readyErr }

func (f *fakeCluster) EnsureNamespace(context.Context, string) error { return nil }

func (f *fakeCluster) GetDeployment(_ context.Context, _, name string) (*appsv1.Deployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dep == nil {
		return nil, apierrors.NewNotFound(schema.GroupResource{Group: "apps", Resource: "deployments"}, name)
	}
	return f.dep.DeepCopy(), nil
}

func (f *fakeCluster) CreateDeployment(_ context.Context, _ string, dep *appsv1.Deployment) (*appsv1.Deployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dep = dep.DeepCopy()
	f.dep.Generation = 1
	f.recomputeStatusLocked()
	return f.dep.DeepCopy(), nil
}

func (f *fakeCluster) UpdateDeployment(_ context.Context, _ string, dep *appsv1.Deployment) (*appsv1.Deployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	gen := int64(1)
	if f.dep != nil {
		gen = f.dep.Generation + 1
	}
	f.dep = dep.DeepCopy()
	f.dep.Generation = gen
	f.recomputeStatusLocked()
	return f.dep.DeepCopy(), nil
}

func (f *fakeCluster) DeleteDeployment(context.Context, string, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dep = nil
	return nil
}

func (f *fakeCluster) recomputeStatusLocked() {
	r := int32(0)
	if f.dep.Spec.Replicas != nil {
		r = *f.dep.Spec.Replicas
	}
	f.dep.Status.ObservedGeneration = f.dep.Generation
	if len(f.dep.Spec.Template.Spec.Containers) > 0 && f.dep.Spec.Template.Spec.Containers[0].Image == f.badImage {
		f.dep.Status.UpdatedReplicas = r
		f.dep.Status.AvailableReplicas = 0
		f.dep.Status.UnavailableReplicas = r
		return
	}
	f.dep.Status.UpdatedReplicas = r
	f.dep.Status.AvailableReplicas = r
	f.dep.Status.UnavailableReplicas = 0
}

func TestExecuteRollbackOnWaveFailure(t *testing.T) {
	clusters := map[string]*fakeCluster{
		"staging": {badImage: "bad:img"},
		"us-east": {badImage: "bad:img"},
		"eu-west": {badImage: "bad:img"},
	}
	factory := func(name string) (ClusterClient, error) {
		cl, ok := clusters[name]
		if !ok {
			return nil, errors.New("unknown cluster")
		}
		return cl, nil
	}

	planV1 := Plan{
		Namespace:      "phoenix",
		Deployment:     "phoenix-api",
		Image:          "good:v1",
		Replicas:       1,
		ReleaseVersion: "v1.0.0",
		Waves: []Wave{
			{Name: "canary", Clusters: []string{"staging"}},
			{Name: "prod-us", Clusters: []string{"us-east"}},
			{Name: "prod-eu", Clusters: []string{"eu-west"}},
		},
	}
	opts := Options{WaveTimeout: 200 * time.Millisecond, PollInterval: 20 * time.Millisecond, RollbackOnFailure: true}

	rep, err := Execute(context.Background(), planV1, factory, opts)
	if err != nil || rep.Status != "succeeded" || len(rep.Waves) != 3 {
		t.Fatalf("v1 rollout failed: err=%v rep=%+v", err, rep)
	}

	// Wave 1 (us-east) unreachable -> Wave 0 (staging) must roll back to v1.0.0, Wave 2 (eu-west) untouched.
	clusters["us-east"].readyErr = errors.New("dial refused")
	planV2 := planV1
	planV2.Image = "good:v2"
	planV2.ReleaseVersion = "v2.0.0"

	rep2, err := Execute(context.Background(), planV2, factory, opts)
	if err == nil || rep2.Status != "rolled_back" || !rep2.RolledBack {
		t.Fatalf("expected rolled_back on wave 1 failure, got err=%v rep=%+v", err, rep2)
	}
	if len(rep2.Waves) != 2 {
		t.Fatalf("expected rollout to halt after wave 1 (2 waves recorded), got %d", len(rep2.Waves))
	}
	if got := clusters["staging"].dep.Annotations[ReleaseVersionAnnotation]; got != "v1.0.0" {
		t.Fatalf("expected staging rolled back to v1.0.0, got %q", got)
	}
	if got := clusters["eu-west"].dep.Generation; got != 1 {
		t.Fatalf("expected eu-west untouched at generation 1, got %d", got)
	}
}
