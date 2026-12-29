# Lab 30: Tools You Have Never Used - Explanations

## 1. Round 1: OPA Gatekeeper, standalone OPA Rego, and Tekton Pipelines

- **OPA Gatekeeper (`v3.24.0`):** Splits reusable policy logic (`ConstraintTemplate` in
  Rego v1) from cluster binding (`Constraint` matching `Pod` in `phoenix`). Notice that
  `PipelineRun` sets `metadata.labels["ledger.io/owner"]` (which Tekton propagates to
  TaskRun pods) so CI pods satisfy the active Gatekeeper admission constraint.
- **Standalone OPA (`v1.23.3`):** `opa test` evaluates `policy.rego` and `policy_test.rego`
  offline in milliseconds, enabling shift-left policy verification in CI before manifests
  reach Kubernetes.
- **Tekton Pipelines (`v1.20.0`):** Composes reusable `Task` steps and `results` into a
  `Pipeline` executed by an immutable `PipelineRun` CRD.

## 2. Round 2: Istio STRICT mTLS and Flagger Progressive Delivery

- **Istio `PeerAuthentication` (`STRICT`):** Enforces mutual TLS across all meshed
  workloads in `phoenix`.
- **Flagger `Canary` + `MetricTemplate` (`v1.45.0`):** When applied to `Deployment/phoenix-api`,
  Flagger initializes `phoenix-api-primary` and Istio `VirtualService`/`DestinationRule`
  objects. On a new PodSpec revision (`APP_VERSION=v2`), Flagger shifts traffic in 25%
  steps up to 50%, evaluates the Prometheus `MetricTemplate` every 10s, and promotes the
  primary Deployment automatically once checks pass.
