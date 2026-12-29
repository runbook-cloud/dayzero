# Lab 27: Rules That Enforce Themselves - Explanations

## 1. Kyverno v1.20.0 CEL policies (Validating, Mutating, Generating)

Kyverno v1.20.0 uses dedicated CEL-native CRDs under `policies.kyverno.io/v1`:
- `ValidatingPolicy` (`require-ledger-pod-standards`) evaluates CEL expressions at
  admission time with `validationActions: [Deny]` and in background scans
  (`evaluation.background.enabled: true`), producing `PolicyReport` objects via the
  reports controller.
- `MutatingPolicy` (`inject-ledger-defaults`) uses CEL `ApplyConfiguration` patches on
  `CREATE` to add `ledger.io/managed-by: kyverno` and set
  `spec.automountServiceAccountToken: false` automatically.
- `GeneratingPolicy` (`generate-tenant-default-deny`) reacts to labeled tenant
  `Namespace` creation via the background controller and generates a `default-deny-ingress`
  `NetworkPolicy` inside the new namespace.

## 2. PolicyException governance

Enabling `features.policyExceptions.enabled=true` lets platform teams carve out narrow,
auditable exemptions (`PolicyException/exempt-phoenix-legacy-probe`) without weakening
cluster-wide policies. Using `matchConditions` scopes the exemption to a single Pod name
(`phoenix-legacy-probe`) in `phoenix`.

## 3. DeletingPolicy (cleanup) and offline kyverno test CI

`DeletingPolicy` (`policies.kyverno.io/v1`, replacing legacy `ClusterCleanupPolicy` in
Kyverno v1.20) runs on a cron schedule via the cleanup controller to garbage-collect
ephemeral debug pods matching `ledger.io/ephemeral=true`.
The `cli-tests/kyverno-test.yaml` suite runs offline via `kyverno test` in CI before
policies are ever applied to a live cluster, catching regressions in CEL expressions early.
