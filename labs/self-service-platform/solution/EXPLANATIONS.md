# Lab 29: Self-Service Platform - Explanations

## 1. Multi-tenant guardrails and storage tiers

`team-payments` and `team-risk` combine four layers of defense in depth:
- Pod Security Admission (`pod-security.kubernetes.io/enforce: restricted`) blocks
  privileged containers at admission time.
- `ResourceQuota` bounds aggregate CPU, memory, pods, and PVCs per tenant; `LimitRange`
  supplies sane per-container defaults.
- Least-privilege `Role`/`RoleBinding` (`tenant-developer`) grants workload CRUD without
  exposing `secrets` or cluster-wide privileges.
- `StorageClass/ledger-fast` pairs `WaitForFirstConsumer` (avoids cross-zone PV pinning)
  with `reclaimPolicy: Retain` (protects payment data from accidental PVC deletion).

## 2. Self-service platform API with CEL validation

`PlatformApp` (`platform.ledger.io/v1alpha1`) models a paved-road tenant API similar to a
Crossplane Composite Resource Definition (XRD). Embedding CEL `x-kubernetes-validations`
directly on the CRD rejects invalid tenant specs (`tier: critical` with `replicas: 1`) at
the Kubernetes API server before any controller or composition runs.

## 3. Scaling, resilience, FinOps, and DORA KPIs

`HorizontalPodAutoscaler` (`minReplicas: 2`, `maxReplicas: 6`) scales `phoenix-billing`
automatically while `PodDisruptionBudget` (`minAvailable: 1`) guarantees at least one
replica stays up during voluntary drains without blocking upgrades. `wren-platform-metrics`
exposes both FinOps tenant cost allocation (`wren_tenant_monthly_cost_usd`) and all four
DORA metrics (deployment frequency, lead time, change failure rate, MTTR).

## 4. Five-fault platform remediation and API audit trail

The 5 injected faults mirror common platform outages: broken Service selector, missing
ConfigMap (`CreateContainerConfigError`), overly broad deny-all `NetworkPolicy`,
impossible PDB (`minAvailable: 3` on a 2-replica Deployment), and a suspended Flux
`Kustomization`. Enabling Kubernetes API audit logging (`/var/log/kubernetes/audit/audit.log`)
provides a tamper-evident record of every tenant and platform mutation.
