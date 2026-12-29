# Lab 30: Tools You Have Never Used

## Situation

On the CNPE exam and in real platform engineering, you are expected to read unfamiliar
CRDs and documentation under time pressure and deliver working controls across multiple
CNCF tools. This capstone splits into two sequential rounds so each round fits comfortably
inside 16 GB RAM:

- **Round 1 (`ROUND=1`, Policy and Pipelines):** OPA Gatekeeper `v3.24.0`, standalone OPA
  `v1.23.3` Rego unit tests, and Tekton Pipelines `v1.20.0`.
- **Round 2 (`ROUND=2`, Mesh and Progressive Delivery):** Istio `1.32.2` `STRICT` mTLS,
  Prometheus `v3.17.0`, and Flagger `v1.45.0` automated canary promotion with a custom
  `MetricTemplate`.

## Build

### Round 1: Policy and Pipelines

Start Round 1 and copy the starter workspace:

```bash
DAYZERO_ROUND=1 make up LAB=tools-you-have-never-used
```

Complete `work/tools-you-have-never-used/round1/`:
1. `gatekeeper/template.yaml` and `gatekeeper/constraint.yaml`: define
   `ConstraintTemplate/k8sledgerlabels` (Rego v1) and `K8sLedgerLabels/require-ledger-owner`
   requiring label `ledger.io/owner` on Pods in `phoenix`.
2. `opa/policy.rego` and `opa/policy_test.rego`: write standalone OPA Rego (`package
   ledger.deploy`) denying unpinned images (missing `@sha256:`) and root containers
   (`runAsNonRoot != true`), with passing unit tests.
3. `tekton/pipeline.yaml`: define `Task/phoenix-verify-task` (emitting result
   `status=verified`), `Pipeline/phoenix-ci`, and `PipelineRun/phoenix-ci-run` in `phoenix`
   (labeled `ledger.io/owner: platform-eng` so it passes Gatekeeper).

Check Round 1, then tear it down before starting Round 2:

```bash
DAYZERO_ROUND=1 make check LAB=tools-you-have-never-used
DAYZERO_ROUND=1 make down LAB=tools-you-have-never-used
```

### Round 2: Mesh and Progressive Delivery

Start Round 2:

```bash
DAYZERO_ROUND=2 make up LAB=tools-you-have-never-used
```

Complete `work/tools-you-have-never-used/round2/`:
1. `mtls.yaml`: `PeerAuthentication/default` (`STRICT`) in `phoenix`.
2. `metric-template.yaml`: Flagger `MetricTemplate/prometheus-up` querying
   `avg(up{job="prometheus"})` from `http://prometheus.monitoring.svc.cluster.local:9090`.
3. `canary.yaml`: Flagger `Canary/phoenix-api` targeting `Deployment/phoenix-api` on port
   `8080` (`interval: 10s`, `stepWeight: 25`, `maxWeight: 50`, `threshold: 2`, referencing
   `prometheus-up`).

Check Round 2:

```bash
DAYZERO_ROUND=2 make check LAB=tools-you-have-never-used
```

Resource footprint: measured peak `~1.04 GiB` container memory in Round 1 (OPA Gatekeeper
`v3.24.0` + Tekton Pipelines `v1.20.0`) and `~983 MiB` in Round 2 (Istio `1.32.2` +
Flagger `v1.45.0` + Prometheus `v3.17.0` + `phoenix-api`), measured via
`docker stats --no-stream` on Apple Silicon macOS with Colima.

## Acceptance Criteria

- **Round 1 (`DAYZERO_ROUND=1 make check LAB=tools-you-have-never-used`)** passes when:
  1. Gatekeeper denies Pods in `phoenix` missing `ledger.io/owner` and admits labeled Pods.
  2. Standalone `opa test` passes all unit tests in `round1/opa/` with zero failures.
  3. Tekton `PipelineRun/phoenix-ci-run` completes with `Succeeded=True` and result
     `status=verified`.
- **Round 2 (`DAYZERO_ROUND=2 make check LAB=tools-you-have-never-used`)** passes when:
  1. `PeerAuthentication/default` enforces `STRICT` mTLS in `phoenix`.
  2. Flagger initializes `Canary/phoenix-api` (`phoenix-api-primary` + Istio
     `VirtualService/phoenix-api`) and automatically promotes a `v2` rollout to
     `Succeeded` gated by `MetricTemplate/prometheus-up`.

## Milestones

1. **Round 1: Inspect Gatekeeper constraints and Tekton PipelineRun:**
   ```bash
   KUBECONFIG=.state/tools-you-have-never-used/kubeconfig \
     kubectl get constrainttemplates,k8sledgerlabels
   KUBECONFIG=.state/tools-you-have-never-used/kubeconfig \
     kubectl -n phoenix get pipelineruns,taskruns
   ```
2. **Round 2: Watch Flagger Canary phases:**
   ```bash
   KUBECONFIG=.state/tools-you-have-never-used/kubeconfig \
     kubectl -n phoenix get canaries,metrictemplates,virtualservices
   ```

## Break It

### 1. Round 1: Verify Gatekeeper blocks an unlabeled Pod in `phoenix`

```bash
KUBECONFIG=.state/tools-you-have-never-used/kubeconfig \
  kubectl -n phoenix run unlabeled-demo \
  --image=docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e \
  --restart=Never -- python3 -c "import time; time.sleep(10)"
```

### 2. Round 2: Inspect Flagger promotion events on `Canary/phoenix-api`

```bash
KUBECONFIG=.state/tools-you-have-never-used/kubeconfig \
  kubectl -n phoenix describe canary phoenix-api | tail -n 20
```

## Explain It

Answer these in `work/tools-you-have-never-used/NOTES.md` before finishing:

1. **Predict-Try-Explain (Gatekeeper vs Kyverno):** How does OPA Gatekeeper's
   `ConstraintTemplate` + `Constraint` split compare to Kyverno's `ValidatingPolicy` when
   rolling out reusable guardrails across multiple teams?
2. **Predict-Try-Explain (Policy + CI interaction):** Why did Tekton's `PipelineRun` need
   `metadata.labels["ledger.io/owner"]` once Gatekeeper was active in `phoenix`?
3. **Predict-Try-Explain (Flagger primary/canary split):** Why does Flagger scale the
   original `Deployment/phoenix-api` to `0` and create `phoenix-api-primary` during
   initialization?
4. **Predict-Try-Explain (Timed exam strategy):** When facing an unfamiliar CNCF CRD on
   the CNPE exam, which `kubectl explain` and controller log checks locate schema or
   reconciliation errors fastest?

When done, tear down Round 2:

```bash
DAYZERO_ROUND=2 make down LAB=tools-you-have-never-used
```
