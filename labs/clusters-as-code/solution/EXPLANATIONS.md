# Lab 18 Reference Explanations: Provision and Test Local Kubernetes Clusters as Code with OpenTofu

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/clusters-as-code/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. Declarative IaC, state drift, and `tofu plan -detailed-exitcode` (`cgoa/terminology/state-drift`, `cgoa/related-practices/infrastructure-as-code`)

- **How OpenTofu detects and reconciles live drift:**
  During `tofu plan -detailed-exitcode`, OpenTofu refreshes each managed resource from the Kubernetes API server and diffs live state against both `terraform.tfstate` and the desired HCL configuration. Exit code `0` means zero drift; exit code `1` means an error; exit code `2` means changes are required (for example, someone ran `kubectl scale deployment/phoenix-team-payments --replicas=2`). Running `tofu apply` restores the declared `replicas = 1` state deterministically.
- **OpenTofu vs GitOps controllers (`cnpe/gitops-cd/gitops-app-and-infra`):**
  OpenTofu reconciles on demand (CI/CD runs or scheduled drift checks) and tracks resources in a state file, making it ideal for cluster/cloud infrastructure and tenant guardrails. GitOps controllers (Argo CD / Flux) continuously reconcile in-cluster state every few minutes from Git without a separate state file.
- **Official references:**
  - OpenTofu Documentation: https://opentofu.org/docs/
  - OpenTofu Testing (`tofu test` and `mock_provider`): https://opentofu.org/docs/cli/commands/test/

### 2. Pre-apply validation (`tofu test` + variable validation) (`cnpe/security-policy/pipeline-security-scanning`, `cnpa/observability-security/policy-engines`)

- **Why `tofu test` with `mock_provider` catches misconfigurations before touching a cluster:**
  Variable `validation` blocks (`replicas >= 1 && pod_limit >= replicas`, refusing `~/.kube/config`) and `tofu test` assertions run in milliseconds in CI with zero live cluster required. In production pipelines, teams pair `tofu test` with `tofu show -json <planfile>` evaluated by OPA/Rego policy checks before any `tofu apply` is approved.
