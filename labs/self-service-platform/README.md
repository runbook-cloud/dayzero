# Lab 29: Self-Service Platform

## Situation

Ledger's platform engineering team is launching a multi-tenant internal Kubernetes platform
for `team-payments` and `team-risk`. Before onboarding teams, you must establish tenant
isolation guardrails, publish a declarative self-service `PlatformApp` API with CEL
validation, deploy scaling and FinOps/DORA metrics, and remediate five injected platform
outages in `platform-ops` and `flux-system` while verifying the Kubernetes API audit trail.

## Build

Start the lab environment and copy the starter workspace:

```bash
make up LAB=self-service-platform
```

Provisioning creates a single-node `kind` `v1.37.0` cluster with:
- Kubernetes API audit logging (`/var/log/kubernetes/audit/audit.log`) for
  `team-payments`, `team-risk`, and `platform-ops`
- In-cluster Gitea `v28.5.0-rootless` and Flux `v2.10.2` (`source-controller` and
  `kustomize-controller`)
- Five injected platform faults in `platform-ops` and `flux-system`:
  1. `Service/phoenix-billing` selects the wrong pod label (`phoenix-billing-wrong`).
  2. `Deployment/phoenix-billing` references a missing `ConfigMap/billing-config`.
  3. `NetworkPolicy/block-all-billing` denies all ingress to `phoenix-billing`.
  4. `PodDisruptionBudget/phoenix-billing-pdb` sets `minAvailable: 3` on a 2-replica
     Deployment, blocking voluntary disruptions.
  5. Flux `Kustomization/platform-baseline` is suspended (`spec.suspend: true`).

Complete the manifests in `work/self-service-platform/`:
1. `manifests/tenants.yaml`: create `team-payments` and `team-risk` namespaces with
   `pod-security.kubernetes.io/enforce: restricted`, `ResourceQuota/tenant-quota`,
   `LimitRange/tenant-limits`, least-privilege `Role/tenant-developer` + `RoleBinding`,
   `StorageClass/ledger-fast` (`WaitForFirstConsumer`, `Retain`), and
   `PVC/payments-data` in `team-payments`.
2. `manifests/platform-api-crd.yaml` and `manifests/platform-app-sample.yaml`: define
   `CRD/platformapps.platform.ledger.io` with CEL `x-kubernetes-validations` enforcing
   `tier in ['standard', 'critical']`, `replicas` 1..10, and `critical` requiring
   `replicas >= 2`; create `PlatformApp/phoenix-checkout` (`critical`, `replicas: 2`).
3. `manifests/scaling-and-metrics.yaml`: create `HPA/phoenix-billing-hpa` (`minReplicas: 2`,
   `maxReplicas: 6`), fix `PDB/phoenix-billing-pdb` (`minAvailable: 1`), and deploy
   `wren-platform-metrics` exposing FinOps (`wren_tenant_monthly_cost_usd`) and all four
   DORA KPI metrics on `:9100/metrics`.
4. `manifests/remediate-faults.yaml` + `flux-repo/`: fix `Service/phoenix-billing`,
   create `ConfigMap/billing-config` (`BILLING_MODE: production`), update
   `NetworkPolicy/block-all-billing` to allow `platform-probe` on TCP `8080`, push
   `flux-repo/baseline/` (`ConfigMap/platform-baseline-marker`) to Gitea, and resume
   Flux `Kustomization/platform-baseline`.

Apply your work and run the acceptance suite:

```bash
make check LAB=self-service-platform
```

Resource footprint: measured peak `~938 MiB` container memory on the single-node `kind`
cluster running Kubernetes API audit logging, Gitea, Flux (`source-controller` and
`kustomize-controller`), `phoenix-billing`, `platform-probe`, and `wren-platform-metrics`
(`docker stats --no-stream` on Apple Silicon macOS with Colima).

## Acceptance Criteria

`make check LAB=self-service-platform` passes when:
1. `team-payments` and `team-risk` enforce Pod Security Admission `restricted`, quotas,
   limits, least-privilege RBAC, and `StorageClass/ledger-fast` (`WaitForFirstConsumer`,
   `Retain`).
2. `PlatformApp/phoenix-checkout` exists, CEL validation rejects a `critical` app with
   `replicas: 1`, and Flux reconciles `ConfigMap/platform-baseline-marker`.
3. `HPA/phoenix-billing-hpa` and `PDB/phoenix-billing-pdb` (`disruptionsAllowed >= 1`) are
   active and `wren-platform-metrics` exposes FinOps and DORA metrics.
4. All 5 injected faults are remediated (`phoenix-billing` 2/2 Ready and reachable from
   `platform-probe`) and the Kubernetes API audit log records tenant/platform mutations.

## Milestones

1. **Inspect tenant guardrails and storage tier:**
   ```bash
   KUBECONFIG=.state/self-service-platform/kubeconfig \
     kubectl get ns team-payments team-risk --show-labels
   KUBECONFIG=.state/self-service-platform/kubeconfig \
     kubectl get storageclass ledger-fast
   ```
2. **Verify Flux baseline reconciliation and FinOps/DORA metrics:**
   ```bash
   KUBECONFIG=.state/self-service-platform/kubeconfig \
     kubectl -n flux-system get kustomizations
   KUBECONFIG=.state/self-service-platform/kubeconfig \
     kubectl -n platform-ops exec deployment/platform-probe -- \
     python3 -c 'import urllib.request; print(urllib.request.urlopen("http://wren-platform-metrics.platform-ops.svc.cluster.local:9100/metrics", timeout=3).read().decode())'
   ```
3. **Run the acceptance suite:** `make check LAB=self-service-platform`.

## Break It

### 1. Test CRD CEL validation against an invalid critical PlatformApp

```bash
KUBECONFIG=.state/self-service-platform/kubeconfig \
  kubectl apply -f - <<'EOF'
apiVersion: platform.ledger.io/v1alpha1
kind: PlatformApp
metadata:
  name: bad-critical-app
  namespace: team-payments
spec:
  owner: team-payments
  tier: critical
  replicas: 1
EOF
```

The API server should reject the resource with `critical tier apps require at least 2 replicas`.

### 2. Inspect Kubernetes API audit events on the control plane

```bash
docker exec dayzero-self-service-platform-control-plane \
  sh -c 'grep -E "\"namespace\":\"(team-payments|platform-ops)\"" /var/log/kubernetes/audit/audit.log | tail -n 5'
```

## Explain It

Answer these in `work/self-service-platform/NOTES.md` before finishing:

1. **Predict-Try-Explain (PSA restricted vs NetworkPolicy):** Which failure mode does Pod
   Security Admission `restricted` prevent that `NetworkPolicy` cannot, and vice versa?
2. **Predict-Try-Explain (WaitForFirstConsumer and Retain):** Why does `ledger-fast` use
   `volumeBindingMode: WaitForFirstConsumer` and `reclaimPolicy: Retain` for stateful
   payment workloads?
3. **Predict-Try-Explain (PDB minAvailable trap):** Why did setting `minAvailable: 3` on a
   2-replica Deployment break cluster upgrades, and how does `disruptionsAllowed` expose it?
4. **Predict-Try-Explain (DORA + FinOps feedback loops):** How do DORA metrics (deployment
   frequency, lead time, change failure rate, MTTR) paired with tenant cost metrics guide
   platform engineering investments?

When done, tear down the environment:

```bash
make down LAB=self-service-platform
```
