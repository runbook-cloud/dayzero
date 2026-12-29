# Lab 18: Provision and Test Local Kubernetes Clusters as Code with OpenTofu (`clusters-as-code`)

## Situation

Ledger's platform team onboards new product teams (`team-payments`, `team-risk`) onto Kubernetes with repeatable multi-tenant guardrails (`Namespace`, `ResourceQuota`, `LimitRange`, default-deny `NetworkPolicy`, and a starter `phoenix-*` service Deployment). Imperative `kubectl` scripts drift silently whenever someone edits a live resource, and they cannot be unit-tested before touching a cluster.

Your task is to author reusable OpenTofu HCL (`work/clusters-as-code/`) with input `validation` blocks, native `tofu test` (`mock_provider`) unit tests, isolated state and kubeconfig paths, and declarative drift detection and remediation.

**Environment:**
- `make up LAB=clusters-as-code` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`, pinned multi-arch digest) with an isolated kubeconfig (`.state/clusters-as-code/kubeconfig`) and OpenTofu state directory (`.state/clusters-as-code/tofu/`). `~/.kube/config` is never touched.
- **Measured memory:** `~614 MiB` peak (`532.2 MiB` baseline after provisioning, `613.6 MiB` after OpenTofu apply and acceptance tests), measured via `docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'` on the `kind` control-plane container on Apple Silicon macOS with Colima (fits comfortably within the 3 GiB budget).

## Build

Author your OpenTofu configuration inside `work/clusters-as-code/` and apply it via `work/clusters-as-code/apply.sh`:

1. **`providers.tf` and `variables.tf`:**
   - Configure `hashicorp/kubernetes` (`~> 3.0`) using `config_path = var.kubeconfig_path`.
   - Validate `var.kubeconfig_path` (non-empty and must not end with `/.kube/config`).
   - Define `var.tenants` (default `team-payments` and `team-risk`) with a `validation` block enforcing `replicas >= 1 && pod_limit >= replicas`.
2. **Reusable tenant module (`modules/tenant/`):**
   - Provisions `kubernetes_namespace_v1` (`ledger.io/managed-by = "opentofu"`), `kubernetes_resource_quota_v1` (`<tenant>-quota`), `kubernetes_limit_range_v1` (`<tenant>-limits`), `kubernetes_network_policy_v1` (`<tenant>-default-deny-ingress`), and `kubernetes_deployment_v1` (`phoenix-<tenant>` with resource requests/limits and HTTP `readinessProbe`).
3. **Native unit tests (`tests/tenant_test.tftest.hcl`):**
   - Use `mock_provider "kubernetes" {}` to verify default tenant planning and `expect_failures` for invalid `replicas = 0` and forbidden `~/.kube/config`.
4. **`apply.sh`:**
   - Runs `tofu init`, `tofu validate`, `tofu test`, and `tofu apply -auto-approve -state="${DAYZERO_STATE_DIR}/tofu/terraform.tfstate" -var="kubeconfig_path=${DAYZERO_KUBECONFIG}"`.

## Acceptance Criteria

Running `make check LAB=clusters-as-code` executes `labs/clusters-as-code/acceptance/` and verifies:

1. `Test01_TofuValidateAndUnitTests`: `tofu validate` and `tofu test` pass in `work/clusters-as-code/`.
2. `Test02_MultiTenantResourcesProvisioned`: `team-payments` and `team-risk` namespaces (`ledger.io/managed-by=opentofu`), `ResourceQuota`, `LimitRange`, `NetworkPolicy`, and Ready `phoenix-<tenant>` Deployments all exist in the cluster.
3. `Test03_IdempotentPlanAndDriftRemediation`: `tofu plan -detailed-exitcode` exits `0` cleanly, detects live replica drift with exit `2`, and reconciles back to `1` replica via `tofu apply` followed by exit `0`.

## Milestones

### Milestone 1: OpenTofu Tenant Module and Native `tofu test` (120-180 min)
- Run `make up LAB=clusters-as-code`, author `providers.tf`, `variables.tf`, `main.tf`, `outputs.tf`, `modules/tenant/`, and `tests/tenant_test.tftest.hcl`.
- Verify offline validation with `tofu init && tofu validate && tofu test`.

### Milestone 2: Isolated Apply, Drift Detection, and Remediation (120-180 min)
- Implement `work/clusters-as-code/apply.sh` and verify idempotent re-plan and live drift reconciliation.
- Verify the full suite with `make check LAB=clusters-as-code`.

## Break It

After all acceptance tests pass, run these two scenarios against your cluster and record what you observe in `work/clusters-as-code/NOTES.md`:

1. **Inject live drift and detect it with `-detailed-exitcode`:**
   Scale `phoenix-team-payments` manually (`kubectl --kubeconfig .state/clusters-as-code/kubeconfig -n team-payments scale deployment/phoenix-team-payments --replicas=2`), run `tofu plan -detailed-exitcode -state=.state/clusters-as-code/tofu/terraform.tfstate -var=kubeconfig_path=.state/clusters-as-code/kubeconfig` inside `work/clusters-as-code` to see exit code `2`, then run `tofu apply` to reconcile it back to `1`.
2. **Test input validation before any API call:**
   Run `tofu plan -var='kubeconfig_path=/Users/example/.kube/config'` inside `work/clusters-as-code` and confirm OpenTofu rejects the forbidden kubeconfig path immediately during variable validation.

## Explain It

Record concise written answers in `work/clusters-as-code/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Declarative IaC vs imperative scripts:** Why does `tofu plan -detailed-exitcode` detect drift reliably while a `kubectl apply` shell script misses deleted resources?
2. **State file security and locking:** Why must `terraform.tfstate` live outside Git, encrypted at rest, with locking enabled in team environments?
3. **OpenTofu vs GitOps controllers:** Where should platform teams draw the boundary between OpenTofu (clusters, IAM, tenant guardrails) and Argo CD / Flux (application workloads)?
4. **Testing IaC safely:** What bugs do `tofu test` with `mock_provider` catch vs what still requires ephemeral cluster integration tests?
5. **What breaks at 10x scale?** Across 50 clusters and 100 teams, how do you split state files for blast-radius isolation and gate PRs with OPA/Rego checks over `tofu show -json`?

### Predict, Try, Explain (`cgoa`, `cnpa`, `cnpe`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations live in `labs/clusters-as-code/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Declarative state and drift (`cgoa/terminology/state-drift`, `cgoa/related-practices/infrastructure-as-code`):**
   - *Predict:* If an engineer manually edits `Deployment/phoenix-team-payments` replicas from `1` to `2` with `kubectl`, what exit code does `tofu plan -detailed-exitcode` return?
   - *Try:* Execute Break It step 1 and check `echo $?` after `tofu plan -detailed-exitcode`.
   - *Explain:* How does OpenTofu's refresh + state comparison reconcile drift compared to a Kubernetes controller's continuous watch loop?

2. **Pre-apply validation and policy gates (`cnpe/security-policy/pipeline-security-scanning`, `cnpa/observability-security/policy-engines`):**
   - *Predict:* When `tofu test` runs `rejects_zero_replicas` with `mock_provider "kubernetes" {}`, does it require a running Kubernetes cluster?
   - *Try:* Run `tofu test` inside `work/clusters-as-code` and run Break It step 2.
   - *Explain:* Why do mature platform teams combine `tofu test` unit tests with OPA/Rego policy checks on `tofu show -json` plans before merging?
