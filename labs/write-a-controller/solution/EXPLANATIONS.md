# Reference Explanations: CRD Validation, CEL, Admission Controllers, and Operator Reconciliation

This file answers the **Predict, try, explain** prompts from `labs/write-a-controller/README.md`.

## 1. CRD Schema CEL Validation (`x-kubernetes-validations`) vs `ValidatingAdmissionPolicy`

### Where each check runs and what it owns
- Both CRD validation rules (`x-kubernetes-validations`) and `ValidatingAdmissionPolicy` execute Common Expression Language (CEL) directly inside `kube-apiserver` with zero external webhook network hops.
- **CRD CEL rules** are embedded in the `CustomResourceDefinition` OpenAPI v3 schema. They express **API-structural invariants** that are always true for the resource type regardless of cluster or team:
  - Cross-field constraints (`self.environment != 'prod' || self.replicas >= 2`).
  - Field immutability using transition rules (`self == oldSelf` on `spec.environment`).
- **`ValidatingAdmissionPolicy` + `ValidatingAdmissionPolicyBinding`** live outside the CRD under `admissionregistration.k8s.io/v1`. They express **cluster governance and policy guardrails** that platform operators can update, audit, or scope per namespace without changing the CRD schema:
  - Blocking `ServiceConfig` objects in `kube-system` or `kube-public`.
  - Disallowing `logLevel: debug` in `prod`.
- **Admission ordering:** In the Kubernetes API request pipeline, schema validation (OpenAPI + CRD CEL) runs before mutating admission webhooks, which run before validating admission (`ValidatingAdmissionPolicy` and validating webhooks), which run before persistence to etcd. Therefore, a request violating both a CRD CEL rule (for example `prod` with `replicas: 1`) and a `ValidatingAdmissionPolicy` rule (for example `logLevel: debug` in `prod`) is rejected at schema validation first, before `ValidatingAdmissionPolicy` evaluates it.

### Official documentation
- Kubernetes Custom Resource validation rules (CEL `x-kubernetes-validations` and transition rules): https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#validation-rules
- Kubernetes ValidatingAdmissionPolicy (`admissionregistration.k8s.io/v1`): https://kubernetes.io/docs/reference/access-authn-authz/validating-admission-policy/
- Kubernetes Admission Control phases: https://kubernetes.io/docs/reference/access-authn-authz/admission-controllers/

## 2. Finalizers vs `ownerReferences` on Deletion

### Why both exist and how they differ
- **`ownerReferences`** drive Kubernetes garbage collection inside `kube-controller-manager`. When the owner (`ServiceConfig`) is deleted, the garbage collector deletes owned dependent objects (`<name>-config` ConfigMap) in the same namespace. Garbage collection cannot edit shared resources (such as removing one key from `wren-service-registry`) or call external APIs.
- **Finalizers** (`metadata.finalizers`) are cooperative locks enforced by `kube-apiserver`. When a user runs `kubectl delete serviceconfig/<name>` on an object that has a finalizer:
  1. `kube-apiserver` does **not** remove the object from etcd; it sets `metadata.deletionTimestamp` and returns immediately (or blocks if `--wait=true`).
  2. The object stays in etcd in a terminating state until a controller runs its cleanup logic and removes its finalizer entry via an `Update`/`Patch`.
  3. If `wren-operator` is stopped, the `ServiceConfig` remains stuck in terminating state with `deletionTimestamp` set and `wren-service-registry` unchanged until the controller starts again and completes cleanup.
  4. Only after `metadata.finalizers` becomes empty does `kube-apiserver` delete the `ServiceConfig` from etcd, at which point Kubernetes garbage collection deletes the owned `<name>-config` ConfigMap.

### Official documentation
- Kubernetes Finalizers: https://kubernetes.io/docs/concepts/overview/working-with-objects/finalizers/
- Kubernetes Owners and Dependents (Garbage Collection): https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/

## 3. Level-Triggered Reconciliation, Informer Watches, and Leader Election Leases

### Why level-triggered watches beat edge-triggered or polling loops
- A **level-triggered** reconciler reads the full current desired state (`ServiceConfig.spec`) and observed cluster state (`ConfigMap`, `wren-service-registry`) on every reconcile and converges them idempotently. If events are coalesced or the controller restarts mid-flight, the next reconcile still converges to the right state.
- Registering `.Owns(&corev1.ConfigMap{})` sets up an informer watch on `ConfigMap` objects and maps events on any ConfigMap with a `ServiceConfig` controller `ownerReference` back to the owning `ServiceConfig` key in the workqueue. Manual drift or accidental deletion of `<name>-config` is healed immediately without waiting for a periodic resync timer.
- **Leader election (`coordination.k8s.io/v1` `Lease`):** Running two replicas without leader election causes both replicas to reconcile the same `ServiceConfig` concurrently, racing on `wren-service-registry` and `status` updates. With `--leader-elect=true`, both replicas compete to acquire and renew a `Lease` object:
  - Only the holder (`spec.holderIdentity`) starts the controller reconcilers.
  - When the leader shuts down gracefully (`SIGTERM` with `LeaderElectionReleaseOnCancel: true`), it clears the Lease so the standby takes over almost immediately.
  - When the leader crashes abruptly (`SIGKILL`), the Lease is not released; the standby waits until `leaseDuration` expires before acquiring the Lease and resuming reconciliation.

### Official documentation
- Kubernetes Controllers and Reconciliation: https://kubernetes.io/docs/concepts/architecture/controller/
- Kubernetes Leases (`coordination.k8s.io/v1`): https://kubernetes.io/docs/concepts/architecture/leases/
- controller-runtime Manager and Leader Election: https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/manager#Options
