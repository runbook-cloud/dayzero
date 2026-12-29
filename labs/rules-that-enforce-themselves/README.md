# Lab 27: Rules That Enforce Themselves

## Situation

Ledger is adopting Kyverno `v1.20.0` as its Kubernetes policy engine to replace manual
security reviews. Platform engineering needs five controls enforced declaratively and
verified with offline CLI tests:
1. Block Pods in enforced namespaces (`ledger.io/policy-scope=enforced`) that lack
   `app.kubernetes.io/part-of=phoenix` or `securityContext.runAsNonRoot=true`.
2. Exempt one legacy diagnostic Pod (`phoenix-legacy-probe` in `phoenix`) via a
   `PolicyException`.
3. Automatically mutate Pods in enforced namespaces to add `ledger.io/managed-by=kyverno`
   and set `spec.automountServiceAccountToken=false`.
4. Automatically generate a `default-deny-ingress` `NetworkPolicy` whenever a new tenant
   namespace labeled `ledger.io/tenant=true` is created.
5. Schedule a `DeletingPolicy` (Kyverno `v1.20` CEL cleanup policy) for ephemeral debug pods (`ledger.io/ephemeral=true`)
   and ship a passing offline `kyverno test` CLI suite.

## Build

Start the lab environment and copy the starter workspace:

```bash
make up LAB=rules-that-enforce-themselves
```

Provisioning creates a single-node `kind` `v1.37.0` cluster with:
- Kyverno `v1.20.0` (admission, background, cleanup, and reports controllers, with
  `features.policyExceptions.enabled=true` and `NetworkPolicy` generation RBAC)
- Namespace `phoenix` labeled `ledger.io/policy-scope=enforced`

Complete the manifests in `work/rules-that-enforce-themselves/`:
1. `policies/validate-pod-labels-and-nonroot.yaml`: `ValidatingPolicy`
   (`policies.kyverno.io/v1`, `require-ledger-pod-standards`) with
   `validationActions: [Deny]`, `evaluation.background.enabled: true`, and CEL checks for
   `app.kubernetes.io/part-of=phoenix` and `runAsNonRoot=true`.
2. `policies/policy-exception.yaml`: `PolicyException` (`policies.kyverno.io/v1`,
   `exempt-phoenix-legacy-probe` in `phoenix`) exempting `phoenix-legacy-probe`.
3. `policies/mutate-pod-defaults.yaml`: `MutatingPolicy` (`policies.kyverno.io/v1`,
   `inject-ledger-defaults`) adding `ledger.io/managed-by=kyverno` and
   `automountServiceAccountToken: false`.
4. `policies/generate-default-deny-netpol.yaml`: `GeneratingPolicy`
   (`policies.kyverno.io/v1`, `generate-tenant-default-deny`) creating
   `NetworkPolicy/default-deny-ingress` in namespaces labeled `ledger.io/tenant=true`.
5. `policies/cleanup-temp-pods.yaml`: `DeletingPolicy` (`policies.kyverno.io/v1`,
   `cleanup-ephemeral-debug-pods`) targeting `ledger.io/ephemeral=true` Pods.
6. `cli-tests/kyverno-test.yaml` and `cli-tests/resources.yaml`: offline `kyverno test`
   unit tests for `require-ledger-pod-standards`.

Apply your policies and run the acceptance suite:

```bash
make check LAB=rules-that-enforce-themselves
```

Resource footprint: measured peak `~1.13 GiB` container memory on the single-node `kind`
cluster running Kyverno `v1.20.0` (all four controllers: admission, background, cleanup,
and reports) plus test pods (`docker stats --no-stream` on Apple Silicon macOS with Colima).

## Acceptance Criteria

`make check LAB=rules-that-enforce-themselves` passes when:
1. Non-compliant Pods in `phoenix` are denied by `ValidatingPolicy`, compliant Pods are
   admitted, and `phoenix-legacy-probe` is admitted via `PolicyException`.
2. Admitted Pods in `phoenix` receive `ledger.io/managed-by=kyverno` and
   `automountServiceAccountToken: false` from `MutatingPolicy`.
3. Creating a namespace labeled `ledger.io/tenant=true` automatically generates
   `NetworkPolicy/default-deny-ingress` inside it.
4. `DeletingPolicy/cleanup-ephemeral-debug-pods` exists, a `PolicyReport` is
   generated in `phoenix`, and the offline `kyverno test` CLI suite passes with 0 failures.

## Milestones

1. **Inspect Kyverno controllers and policies:**
   ```bash
   KUBECONFIG=.state/rules-that-enforce-themselves/kubeconfig \
     kubectl -n kyverno get pods
   KUBECONFIG=.state/rules-that-enforce-themselves/kubeconfig \
     kubectl get validatingpolicies,mutatingpolicies,generatingpolicies,deletingpolicies
   ```
2. **Run offline `kyverno test` via pinned container:**
   ```bash
   docker run --rm -v "$(pwd)/work/rules-that-enforce-themselves:/work" \
     reg.kyverno.io/kyverno/kyverno-cli:v1.20.0@sha256:bd2b8b7c9d550ecf04e0bacaf351adce2f82ce67fd3f291075edcee7f8ab4ab4 \
     test /work/cli-tests
   ```
3. **Run the acceptance suite:** `make check LAB=rules-that-enforce-themselves`.

## Break It

### 1. Attempt to create a non-compliant Pod in `phoenix`

```bash
KUBECONFIG=.state/rules-that-enforce-themselves/kubeconfig \
  kubectl -n phoenix run noncompliant-demo \
  --image=docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e \
  --restart=Never -- python3 -c "import time; time.sleep(10)"
```

Admission should deny the Pod with the CEL validation messages.

### 2. Trigger automatic NetworkPolicy generation on a new tenant namespace

```bash
KUBECONFIG=.state/rules-that-enforce-themselves/kubeconfig \
  kubectl create namespace phoenix-demo-tenant
KUBECONFIG=.state/rules-that-enforce-themselves/kubeconfig \
  kubectl label namespace phoenix-demo-tenant ledger.io/tenant=true
sleep 4
KUBECONFIG=.state/rules-that-enforce-themselves/kubeconfig \
  kubectl -n phoenix-demo-tenant get networkpolicy default-deny-ingress
KUBECONFIG=.state/rules-that-enforce-themselves/kubeconfig \
  kubectl delete namespace phoenix-demo-tenant
```

## Explain It

Answer these in `work/rules-that-enforce-themselves/NOTES.md` before finishing:

1. **Predict-Try-Explain (ValidatingPolicy vs Audit/PolicyReport):** How does setting
   `validationActions: [Audit]` vs `[Deny]` change admission behavior and `PolicyReport`
   output for existing vs newly created Pods?
2. **Predict-Try-Explain (PolicyException blast radius):** Why does Kyverno disable
   `PolicyException` by default in Helm (`features.policyExceptions.enabled=false`), and
   how should RBAC restrict who can create `PolicyException` resources?
3. **Predict-Try-Explain (Generation RBAC):** Why did `env/up.sh` add an aggregated
   `ClusterRole` (`rbac.kyverno.io/aggregate-to-background-controller: "true"`) for
   `GeneratingPolicy` to create `NetworkPolicy` objects?
4. **Predict-Try-Explain (High availability and failurePolicy):** When running Kyverno
   in production, how do admission controller replicas, `failurePolicy` (`Fail` vs
   `Ignore`), and webhook `namespaceSelector` prevent cluster-wide deadlocks during an
   upgrade?

When done, tear down the environment:

```bash
make down LAB=rules-that-enforce-themselves
```
