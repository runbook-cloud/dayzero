package controller

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"dayzero.local/write-a-controller/api/v1alpha1"
)

func TestReconcileCreateAndFinalizerDelete(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add corev1 to scheme: %v", err)
	}
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("add v1alpha1 to scheme: %v", err)
	}

	sc := &v1alpha1.ServiceConfig{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "phoenix-checkout",
			Namespace:  "default",
			Generation: 1,
		},
		Spec: v1alpha1.ServiceConfigSpec{
			ServiceName: "phoenix-checkout",
			Environment: "staging",
			Replicas:    2,
			Port:        8080,
			LogLevel:    "info",
		},
	}

	cl := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(sc).
		WithStatusSubresource(&v1alpha1.ServiceConfig{}).
		Build()

	reconciler := &ServiceConfigReconciler{Client: cl, Scheme: scheme}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "default", Name: "phoenix-checkout"}}
	ctx := context.Background()

	// First reconcile adds finalizer.
	if _, err := reconciler.Reconcile(ctx, req); err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	// Second reconcile creates owned ConfigMap, registry entry, and status.
	if _, err := reconciler.Reconcile(ctx, req); err != nil {
		t.Fatalf("second reconcile: %v", err)
	}

	var gotSC v1alpha1.ServiceConfig
	if err := cl.Get(ctx, req.NamespacedName, &gotSC); err != nil {
		t.Fatalf("get ServiceConfig: %v", err)
	}
	if gotSC.Status.ObservedGeneration != 1 || gotSC.Status.ConfigMapName != "phoenix-checkout-config" || !gotSC.Status.Registered {
		t.Fatalf("unexpected status: %+v", gotSC.Status)
	}
	cond := meta.FindStatusCondition(gotSC.Status.Conditions, ConditionReady)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected Ready=True condition, got %+v", gotSC.Status.Conditions)
	}

	var childCM corev1.ConfigMap
	if err := cl.Get(ctx, types.NamespacedName{Namespace: "default", Name: "phoenix-checkout-config"}, &childCM); err != nil {
		t.Fatalf("get owned ConfigMap: %v", err)
	}
	if childCM.Data["PORT"] != "8080" || childCM.Data["REPLICAS"] != "2" {
		t.Fatalf("unexpected owned ConfigMap data: %+v", childCM.Data)
	}

	var regCM corev1.ConfigMap
	if err := cl.Get(ctx, types.NamespacedName{Namespace: "default", Name: RegistryConfigMapName}, &regCM); err != nil {
		t.Fatalf("get registry ConfigMap: %v", err)
	}
	if regCM.Data["phoenix-checkout"] != "phoenix-checkout:staging:8080:2" {
		t.Fatalf("unexpected registry entry: %q", regCM.Data["phoenix-checkout"])
	}

	// Delete CR and reconcile finalizer cleanup.
	if err := cl.Delete(ctx, &gotSC); err != nil {
		t.Fatalf("delete ServiceConfig: %v", err)
	}
	if _, err := reconciler.Reconcile(ctx, req); err != nil {
		t.Fatalf("delete reconcile: %v", err)
	}

	if err := cl.Get(ctx, types.NamespacedName{Namespace: "default", Name: RegistryConfigMapName}, &regCM); err != nil {
		t.Fatalf("get registry ConfigMap after delete: %v", err)
	}
	if _, exists := regCM.Data["phoenix-checkout"]; exists {
		t.Fatalf("expected phoenix-checkout removed from registry, got %+v", regCM.Data)
	}
}
