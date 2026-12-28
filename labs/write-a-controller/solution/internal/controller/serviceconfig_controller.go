package controller

import (
	"context"
	"fmt"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"dayzero.local/write-a-controller/api/v1alpha1"
)

const (
	// FinalizerName blocks ServiceConfig deletion until shared registry cleanup succeeds.
	FinalizerName = "wren.ledger.example/finalizer"
	// RegistryConfigMapName is the shared, non-owned ConfigMap recording active services.
	RegistryConfigMapName = "wren-service-registry"
	// ConditionReady is the primary readiness condition type on ServiceConfig.
	ConditionReady = "Ready"
)

// ServiceConfigReconciler reconciles ServiceConfig custom resources.
type ServiceConfigReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// SetupWithManager registers the controller and owned ConfigMap watch with the manager.
func (r *ServiceConfigReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.ServiceConfig{}).
		Owns(&corev1.ConfigMap{}).
		Complete(r)
}

// Reconcile converges owned ConfigMaps, shared registry state, and ServiceConfig status.
func (r *ServiceConfigReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var sc v1alpha1.ServiceConfig
	if err := r.Get(ctx, req.NamespacedName, &sc); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !sc.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&sc, FinalizerName) {
			if err := r.deregisterService(ctx, sc.Namespace, sc.Name); err != nil {
				return ctrl.Result{}, err
			}
			controllerutil.RemoveFinalizer(&sc, FinalizerName)
			if err := r.Update(ctx, &sc); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if !controllerutil.ContainsFinalizer(&sc, FinalizerName) {
		controllerutil.AddFinalizer(&sc, FinalizerName)
		if err := r.Update(ctx, &sc); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	cmName := sc.Name + "-config"
	if err := r.reconcileConfigMap(ctx, &sc, cmName); err != nil {
		return ctrl.Result{}, err
	}

	if err := r.registerService(ctx, &sc); err != nil {
		return ctrl.Result{}, err
	}

	if err := r.reconcileStatus(ctx, &sc, cmName); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

func (r *ServiceConfigReconciler) reconcileConfigMap(ctx context.Context, sc *v1alpha1.ServiceConfig, cmName string) error {
	logLevel := sc.Spec.LogLevel
	if logLevel == "" {
		logLevel = "info"
	}

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      cmName,
			Namespace: sc.Namespace,
		},
	}

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, cm, func() error {
		if cm.Labels == nil {
			cm.Labels = make(map[string]string)
		}
		cm.Labels["app.kubernetes.io/managed-by"] = "wren-operator"
		cm.Labels["platform.ledger.example/service"] = sc.Spec.ServiceName
		cm.Data = map[string]string{
			"SERVICE_NAME": sc.Spec.ServiceName,
			"ENVIRONMENT":  sc.Spec.Environment,
			"REPLICAS":     strconv.Itoa(int(sc.Spec.Replicas)),
			"PORT":         strconv.Itoa(int(sc.Spec.Port)),
			"LOG_LEVEL":    logLevel,
		}
		return controllerutil.SetControllerReference(sc, cm, r.Scheme)
	})
	return err
}

func registryEntryValue(sc *v1alpha1.ServiceConfig) string {
	return fmt.Sprintf("%s:%s:%d:%d", sc.Spec.ServiceName, sc.Spec.Environment, sc.Spec.Port, sc.Spec.Replicas)
}

func (r *ServiceConfigReconciler) registerService(ctx context.Context, sc *v1alpha1.ServiceConfig) error {
	key := types.NamespacedName{Namespace: sc.Namespace, Name: RegistryConfigMapName}
	val := registryEntryValue(sc)

	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var reg corev1.ConfigMap
		err := r.Get(ctx, key, &reg)
		if apierrors.IsNotFound(err) {
			reg = corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      RegistryConfigMapName,
					Namespace: sc.Namespace,
					Labels: map[string]string{
						"app.kubernetes.io/managed-by": "wren-operator",
					},
				},
				Data: map[string]string{
					sc.Name: val,
				},
			}
			if createErr := r.Create(ctx, &reg); apierrors.IsAlreadyExists(createErr) {
				return apierrors.NewConflict(corev1.Resource("configmaps"), RegistryConfigMapName, createErr)
			} else {
				return createErr
			}
		}
		if err != nil {
			return err
		}
		if reg.Data != nil && reg.Data[sc.Name] == val {
			return nil
		}
		if reg.Data == nil {
			reg.Data = make(map[string]string)
		}
		reg.Data[sc.Name] = val
		return r.Update(ctx, &reg)
	})
}

func (r *ServiceConfigReconciler) deregisterService(ctx context.Context, namespace, name string) error {
	key := types.NamespacedName{Namespace: namespace, Name: RegistryConfigMapName}

	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var reg corev1.ConfigMap
		err := r.Get(ctx, key, &reg)
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, exists := reg.Data[name]; !exists {
			return nil
		}
		delete(reg.Data, name)
		return r.Update(ctx, &reg)
	})
}

func (r *ServiceConfigReconciler) reconcileStatus(ctx context.Context, sc *v1alpha1.ServiceConfig, cmName string) error {
	readyCond := meta.FindStatusCondition(sc.Status.Conditions, ConditionReady)
	unchanged := sc.Status.ObservedGeneration == sc.Generation &&
		sc.Status.ConfigMapName == cmName &&
		sc.Status.Registered &&
		readyCond != nil &&
		readyCond.Status == metav1.ConditionTrue &&
		readyCond.Reason == "Reconciled" &&
		readyCond.ObservedGeneration == sc.Generation
	if unchanged {
		return nil
	}

	sc.Status.ObservedGeneration = sc.Generation
	sc.Status.ConfigMapName = cmName
	sc.Status.Registered = true
	meta.SetStatusCondition(&sc.Status.Conditions, metav1.Condition{
		Type:               ConditionReady,
		Status:             metav1.ConditionTrue,
		ObservedGeneration: sc.Generation,
		Reason:             "Reconciled",
		Message:            fmt.Sprintf("reconciled ConfigMap %s and updated %s", cmName, RegistryConfigMapName),
	})
	return r.Status().Update(ctx, sc)
}
