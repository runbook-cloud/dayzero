package acceptance_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const pauseImage = "registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a"

var (
	resourceFlavorGVR = schema.GroupVersionResource{
		Group:    "kueue.x-k8s.io",
		Version:  "v1beta2",
		Resource: "resourceflavors",
	}
	clusterQueueGVR = schema.GroupVersionResource{
		Group:    "kueue.x-k8s.io",
		Version:  "v1beta2",
		Resource: "clusterqueues",
	}
	localQueueGVR = schema.GroupVersionResource{
		Group:    "kueue.x-k8s.io",
		Version:  "v1beta2",
		Resource: "localqueues",
	}
)

func requireKubeconfig(t *testing.T) string {
	t.Helper()
	kc := os.Getenv("DAYZERO_KUBECONFIG")
	if kc == "" {
		t.Fatal("DAYZERO_KUBECONFIG is not set; run make up LAB=share-the-gpus first")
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
		time.Sleep(1 * time.Second)
	}
	if lastErr != nil {
		t.Fatalf("timed out after %v waiting for %s (last error: %v)", timeout, desc, lastErr)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func submitGPUJob(t *testing.T, cs *kubernetes.Clientset, ns, name, localQueue, priorityClass string, parallelism int32, gpusPerPod string) {
	t.Helper()
	suspend := true
	p := parallelism
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels: map[string]string{
				"kueue.x-k8s.io/queue-name":     localQueue,
				"kueue.x-k8s.io/priority-class": priorityClass,
			},
		},
		Spec: batchv1.JobSpec{
			Suspend:     &suspend,
			Parallelism: &p,
			Completions: &p,
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers: []corev1.Container{
						{
							Name:  "trainer",
							Image: pauseImage,
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:                    resource.MustParse("1"),
									corev1.ResourceMemory:                 resource.MustParse("1Gi"),
									corev1.ResourceName("nvidia.com/gpu"): resource.MustParse(gpusPerPod),
								},
								Limits: corev1.ResourceList{
									corev1.ResourceName("nvidia.com/gpu"): resource.MustParse(gpusPerPod),
								},
							},
						},
					},
				},
			},
		},
	}
	if _, err := cs.BatchV1().Jobs(ns).Create(context.Background(), job, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create job %s/%s: %v", ns, name, err)
	}
	t.Cleanup(func() {
		bg := metav1.DeletePropagationBackground
		_ = cs.BatchV1().Jobs(ns).Delete(context.Background(), name, metav1.DeleteOptions{PropagationPolicy: &bg})
	})
}

func waitJobSuspended(t *testing.T, cs *kubernetes.Clientset, ns, name string, wantSuspended bool, timeout time.Duration) {
	t.Helper()
	waitUntil(t, timeout, fmt.Sprintf("job %s/%s suspend=%v", ns, name, wantSuspended), func() (bool, error) {
		j, err := cs.BatchV1().Jobs(ns).Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		got := j.Spec.Suspend != nil && *j.Spec.Suspend
		return got == wantSuspended, nil
	})
}

func Test01_GPUNodesAndKueueTopologyReady(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	nodes, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: "gpu-pool=h100"})
	if err != nil || len(nodes.Items) < 4 {
		t.Fatalf("expected 4 simulated GPU nodes (gpu-pool=h100), err=%v count=%d", err, len(nodes.Items))
	}

	if _, err := dyn.Resource(resourceFlavorGVR).Get(ctx, "h100-flavor", metav1.GetOptions{}); err != nil {
		t.Fatalf("ResourceFlavor h100-flavor missing: %v", err)
	}

	for _, cq := range []string{"team-payments-cq", "team-risk-cq"} {
		obj, err := dyn.Resource(clusterQueueGVR).Get(ctx, cq, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("ClusterQueue %s missing: %v", cq, err)
		}
		cohort, _, _ := unstructured.NestedString(obj.Object, "spec", "cohortName")
		if cohort != "ledger-gpu-cohort" {
			t.Errorf("ClusterQueue %s: expected cohortName ledger-gpu-cohort, got %q", cq, cohort)
		}
	}

	if _, err := dyn.Resource(localQueueGVR).Namespace("team-payments").Get(ctx, "team-payments-lq", metav1.GetOptions{}); err != nil {
		t.Fatalf("LocalQueue team-payments/team-payments-lq missing: %v", err)
	}
	if _, err := dyn.Resource(localQueueGVR).Namespace("team-risk").Get(ctx, "team-risk-lq", metav1.GetOptions{}); err != nil {
		t.Fatalf("LocalQueue team-risk/team-risk-lq missing: %v", err)
	}
}

func Test02_QuotaAdmissionBorrowingAndPreemption(t *testing.T) {
	cs, dyn := newClients(t)
	ctx := context.Background()

	// 1. team-payments uses its 4 nominal GPUs (2 pods x 2 GPUs).
	submitGPUJob(t, cs, "team-payments", "pay-nominal", "team-payments-lq", "low-priority", 2, "2")
	waitJobSuspended(t, cs, "team-payments", "pay-nominal", false, 30*time.Second)

	// 2. team-payments borrows team-risk's 4 idle GPUs from ledger-gpu-cohort (2 pods x 2 GPUs).
	submitGPUJob(t, cs, "team-payments", "pay-borrow", "team-payments-lq", "low-priority", 2, "2")
	waitJobSuspended(t, cs, "team-payments", "pay-borrow", false, 30*time.Second)

	// 3. A 3rd job exceeding the 8-GPU cohort must stay queued (suspend=true).
	submitGPUJob(t, cs, "team-payments", "pay-queued", "team-payments-lq", "low-priority", 1, "2")
	time.Sleep(4 * time.Second)
	qJob, err := cs.BatchV1().Jobs("team-payments").Get(ctx, "pay-queued", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get pay-queued: %v", err)
	}
	if qJob.Spec.Suspend == nil || !*qJob.Spec.Suspend {
		t.Fatalf("expected pay-queued to remain suspended when cohort 8 GPUs are saturated")
	}

	// 4. team-risk submits a high-priority 4-GPU job; Kueue must preempt one of team-payments's jobs
	// and admit team-risk/risk-urgent to reclaim its nominal 4 GPUs.
	submitGPUJob(t, cs, "team-risk", "risk-urgent", "team-risk-lq", "high-priority", 2, "2")
	waitJobSuspended(t, cs, "team-risk", "risk-urgent", false, 45*time.Second)

	// Verify at least one of team-payments's previously running jobs was preempted (re-suspended).
	waitUntil(t, 20*time.Second, "one team-payments job preempted (suspend=true)", func() (bool, error) {
		j1, err1 := cs.BatchV1().Jobs("team-payments").Get(ctx, "pay-nominal", metav1.GetOptions{})
		j2, err2 := cs.BatchV1().Jobs("team-payments").Get(ctx, "pay-borrow", metav1.GetOptions{})
		if err1 != nil || err2 != nil {
			return false, nil
		}
		s1 := j1.Spec.Suspend != nil && *j1.Spec.Suspend
		s2 := j2.Spec.Suspend != nil && *j2.Spec.Suspend
		return s1 || s2, nil
	})

	// Verify team-risk-cq reports admittedWorkloads >= 1 (ClusterQueue status updates asynchronously).
	waitUntil(t, 15*time.Second, "team-risk-cq admittedWorkloads >= 1", func() (bool, error) {
		cq, err := dyn.Resource(clusterQueueGVR).Get(ctx, "team-risk-cq", metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		admitted, _, _ := unstructured.NestedInt64(cq.Object, "status", "admittedWorkloads")
		return admitted >= 1, nil
	})
}

func Test03_CleanupReleasesCohortQuota(t *testing.T) {
	_, dyn := newClients(t)
	ctx := context.Background()

	for _, cqName := range []string{"team-payments-cq", "team-risk-cq"} {
		waitUntil(t, 30*time.Second, cqName+" admittedWorkloads == 0", func() (bool, error) {
			cq, err := dyn.Resource(clusterQueueGVR).Get(ctx, cqName, metav1.GetOptions{})
			if err != nil {
				return false, err
			}
			admitted, _, _ := unstructured.NestedInt64(cq.Object, "status", "admittedWorkloads")
			return admitted == 0, nil
		})
	}
}
