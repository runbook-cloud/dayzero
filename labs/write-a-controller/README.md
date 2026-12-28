# Lab 2: Write a Kubernetes Controller with Finalizers and Leader Election (`write-a-controller`)

## Situation

Ledger's product teams (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`, `phoenix-ledger`) deploy services into shared Kubernetes clusters. Previously, onboarding or changing a service meant editing raw ConfigMaps by hand and opening a ticket to add or remove the service from Ledger's internal service registry. Manual edits drifted, stale entries lingered after services were decommissioned, and invalid production settings (such as single-replica production services or debug logging in prod) slipped into clusters.

Your task is to build `wren-operator`, a Kubernetes controller in Go for Ledger's platform team, together with its `ServiceConfig` Custom Resource Definition (`platform.ledger.example/v1alpha1`) and native Kubernetes `ValidatingAdmissionPolicy`. Product teams apply one declarative `ServiceConfig` object, and `wren-operator` continuously reconciles an owned per-service `ConfigMap`, maintains a shared `wren-service-registry` `ConfigMap` across services, cleans up shared registry entries via a finalizer on deletion, reports `status.conditions`, and supports active-standby high availability through `Lease`-based leader election.

**Environment and simulation disclosure:**
- Your local lab environment runs a single-node `kind` cluster (`Kubernetes v1.37.0`) using an isolated kubeconfig at `.state/write-a-controller/kubeconfig` (`0600`). `~/.kube/config` is never read or modified.
- Instead of calling an external cloud DNS or service catalog API, Ledger's shared registry is modeled inside the cluster as a non-owned `ConfigMap` named `wren-service-registry` in the same namespace as each `ServiceConfig`. This exercises the exact same operational distinction as an external API: Kubernetes garbage collection (`ownerReferences`) deletes the owned per-service `ConfigMap`, while a finalizer is required to clean up the shared registry entry.
- **Measured memory:** ~587 MiB total (~556 MiB for the single-node `kind` control-plane container via `docker stats --no-stream` plus ~31 MiB RSS for `wren-operator` via `ps -o rss=`), measured on Apple Silicon macOS (`arm64`) with Colima (`linux/arm64`, Docker 29.2.1); `lab.yaml` budgets `ram_gb: 2` for headroom.

## Build

Implement `wren-operator` and its Kubernetes manifests inside `work/write-a-controller` (Go module `dayzero.local/write-a-controller`, binary package `./cmd/wren-operator`).

### 1. Custom Resource Definition (`config/crd/serviceconfigs.yaml`)

Define a namespaced `apiextensions.k8s.io/v1` CRD named `serviceconfigs.platform.ledger.example`:

- Group: `platform.ledger.example`, Version: `v1alpha1` (`served: true`, `storage: true`)
- Kind: `ServiceConfig`, ListKind: `ServiceConfigList`, Plural: `serviceconfigs`, Singular: `serviceconfig`, ShortNames: `["svccfg"]`
- Enable `subresources.status: {}` and at least three `additionalPrinterColumns` (for example `Service`, `Env`, `Replicas`, `Ready`, `Age`).
- `spec` fields:
  - `serviceName` (required string): must match `^phoenix-[a-z0-9-]+$` (length 9 to 63).
  - `environment` (required string): enum `dev`, `staging`, `prod`. Must be immutable after creation using a CRD CEL transition rule (`self == oldSelf`).
  - `replicas` (required integer): minimum `1`, maximum `20`.
  - `port` (required integer): minimum `1024`, maximum `65535`.
  - `logLevel` (optional string, default `info`): enum `debug`, `info`, `warn`, `error`.
- Cross-field CRD CEL validation rule (`x-kubernetes-validations` on `spec`):
  - When `spec.environment == 'prod'`, `spec.replicas` must be `>= 2`.
- `status` fields:
  - `observedGeneration` (int64)
  - `configMapName` (string)
  - `registered` (boolean)
  - `conditions` (standard Kubernetes condition list keyed by `type`)

### 2. Admission Policy (`config/policy/validating-admission-policy.yaml`)

Define an `admissionregistration.k8s.io/v1` `ValidatingAdmissionPolicy` and `ValidatingAdmissionPolicyBinding` (with `validationActions: [Deny]`, `failurePolicy: Fail`) targeting `CREATE` and `UPDATE` on `platform.ledger.example/v1alpha1` `serviceconfigs`:

1. Reject `ServiceConfig` resources in `kube-system` or `kube-public`.
2. Reject `ServiceConfig` resources where `spec.environment == 'prod'` and `spec.logLevel == 'debug'`.

### 3. CLI Flags and Exit Codes (`./cmd/wren-operator`)

Support the following flags:

- `--kubeconfig <path>`: Path to the kubeconfig file. If omitted, fall back only to `KUBECONFIG`. Never read `~/.kube/config`. Exit `2` if missing, empty, unreadable, or invalid.
- `--health-probe-bind-address <addr>`: Listen address for `GET /healthz` and `GET /readyz` (default `127.0.0.1:8081`, `"0"` disables). Both endpoints must return HTTP `200` when the manager is running.
- `--metrics-bind-address <addr>`: Listen address for metrics (default `"0"` disabled).
- `--leader-elect`: Boolean (default `false`) enabling `coordination.k8s.io/v1` `Lease` leader election.
- `--leader-election-id <name>`: Name of the `Lease` object (default `wren-operator-leader`).
- `--leader-election-namespace <ns>`: Namespace for the `Lease` object (default `default`).
- `--leader-election-identity <id>`: Explicit `spec.holderIdentity` for the `Lease` (defaults to hostname when omitted).
- `--lease-duration <duration>`: Lease duration (default `15s`).
- `--renew-deadline <duration>`: Lease renew deadline (default `10s`, must be `< lease-duration`).
- `--retry-period <duration>`: Lease retry period (default `2s`, must be `< renew-deadline`).

Exit codes:
- `0`: graceful shutdown after `SIGINT` or `SIGTERM`.
- `1`: manager or controller startup/runtime error.
- `2`: invalid flags or missing/unreadable kubeconfig.

### 4. Reconciliation Behaviour

Watch `ServiceConfig` resources and owned `ConfigMap` resources across all namespaces:

- **Finalizer:** Use `wren.ledger.example/finalizer`.
- **When not being deleted (`deletionTimestamp` is zero):**
  1. Ensure `wren.ledger.example/finalizer` is present in `metadata.finalizers`.
  2. Create or update an owned `ConfigMap` named `<name>-config` in the same namespace with:
     - Controller `ownerReference` pointing to the `ServiceConfig` (`controller: true`, `blockOwnerDeletion: true`).
     - Labels `app.kubernetes.io/managed-by: wren-operator` and `platform.ledger.example/service: <spec.serviceName>`.
     - Data keys: `SERVICE_NAME`, `ENVIRONMENT`, `REPLICAS`, `PORT`, `LOG_LEVEL` (defaulting `LOG_LEVEL` to `info` if empty).
  3. Create or update the shared `ConfigMap` named `wren-service-registry` in the same namespace **without** `ownerReferences`, setting `data["<cr-name>"] = "<serviceName>:<environment>:<port>:<replicas>"`. Handle optimistic concurrency conflicts safely.
  4. Update the `ServiceConfig` status subresource (only when values change) with `observedGeneration`, `configMapName: "<name>-config"`, `registered: true`, and a `Ready` condition (`status: "True"`, `reason: "Reconciled"`).
- **Drift self-healing:** Manual edits to or deletion of `<name>-config` must be automatically healed by watch-driven reconciliation without restarting the controller.
- **When being deleted (`deletionTimestamp` is non-zero):**
  1. Remove `<cr-name>` from `wren-service-registry` (if the ConfigMap and key exist), leaving the ConfigMap and other services' entries intact.
  2. Remove `wren.ledger.example/finalizer` from `metadata.finalizers` so Kubernetes completes deletion of the `ServiceConfig` and garbage-collects `<name>-config` via `ownerReferences`.

## Acceptance Criteria

Run `make check LAB=write-a-controller` to execute the black-box acceptance suite in `labs/write-a-controller/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_BuildAndRaceClean`: `./cmd/wren-operator` compiles cleanly with `-race`, and `go test -race -count=1 ./...` passes in your workspace.
2. `Test02_CRDAndCELValidation`: `config/crd/serviceconfigs.yaml` and `config/policy/validating-admission-policy.yaml` apply cleanly, the CRD establishes with `status` subresource and printer columns, OpenAPI/CEL rules reject bad service names, single-replica `prod`, and `spec.environment` mutation, and `ValidatingAdmissionPolicy` rejects `prod` debug logging and `kube-system` creation.
3. `Test03_ReconcileCreateUpdateAndDrift`: Creating a `ServiceConfig` produces the owned `<name>-config` ConfigMap, shared `wren-service-registry` entry, and `Ready=True` status; updating `spec` converges all three and increments `observedGeneration`; manually editing or deleting `<name>-config` self-heals automatically.
4. `Test04_FinalizerCleanupOnDelete`: Deleting a `ServiceConfig` while `wren-operator` is stopped leaves it held in terminating state with `wren.ledger.example/finalizer`; starting `wren-operator` removes the key from `wren-service-registry`, strips the finalizer, deletes the CR, and lets Kubernetes garbage-collect `<name>-config`.
5. `Test05_LeaderElectionFailover`: Running two replicas with `--leader-elect=true` elects one holder on the `Lease`; hard-killing (`SIGKILL`) the leader causes the standby replica to acquire the `Lease` after expiry and reconcile new `ServiceConfig` objects.
6. `Test06_CleanShutdownAndKubeconfigIsolation`: Running without `--kubeconfig` or `KUBECONFIG` exits `2` even when `$HOME/.kube/config` exists; sending `SIGTERM` to a running operator exits `0` cleanly within 5 seconds with zero race warnings.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: CRD Schema, CEL Validation, and ValidatingAdmissionPolicy (60-90 min)
- Author `config/crd/serviceconfigs.yaml` with OpenAPI v3 schema, CEL validation rules (cross-field `prod` replicas check and immutable `environment`), `status` subresource, and printer columns.
- Author `config/policy/validating-admission-policy.yaml` blocking `kube-system`/`kube-public` and `prod` `debug` logging.
- Verify with `make check LAB=write-a-controller TEST='Test01|Test02'`.

### Milestone 2: Core Reconciliation Loop, Status Conditions, and Drift Self-Healing (60-90 min)
- Define Go API types for `platform.ledger.example/v1alpha1` `ServiceConfig` and wire isolated kubeconfig loading, `/healthz`, and `/readyz`.
- Implement level-triggered reconciliation of `<name>-config` (with controller `ownerReference`), `wren-service-registry` (with conflict retry), and `status.conditions`, plus an owned `ConfigMap` watch for drift self-healing.
- Verify with `make check LAB=write-a-controller TEST='Test01|Test02|Test03'`.

### Milestone 3: Finalizer Cleanup on Deletion (60-90 min)
- Add `wren.ledger.example/finalizer` on active resources and handle non-zero `deletionTimestamp` by removing the service entry from `wren-service-registry` before removing the finalizer.
- Write unit tests covering create, update, and finalizer deletion paths.
- Verify with `make check LAB=write-a-controller TEST='Test04'`.

### Milestone 4: Leader Election Failover and Clean Shutdown (60-90 min)
- Wire `--leader-elect`, `--leader-election-id`, `--leader-election-namespace`, `--leader-election-identity`, and lease duration flags into the manager with `ReleaseOnCancel`.
- Ensure `SIGINT`/`SIGTERM` cleanly stops the manager with exit code `0` and zero race warnings.
- Verify the full suite with `make check LAB=write-a-controller`.

## Break It

After all acceptance tests pass, inject these two failures against your own build and record what you observe in `work/write-a-controller/NOTES.md`:

1. **Stuck terminating CR when the controller is down:**
   Start your operator (`go run ./cmd/wren-operator --kubeconfig ../../.state/write-a-controller/kubeconfig`), apply a `ServiceConfig` named `phoenix-break-1` in `default`, and verify `kubectl --kubeconfig .state/write-a-controller/kubeconfig get svccfg phoenix-break-1` shows `READY=True` and `wren-service-registry` contains `phoenix-break-1`. Stop the operator (`Ctrl-C`), then run `kubectl --kubeconfig .state/write-a-controller/kubeconfig delete svccfg phoenix-break-1 --wait=false`. Confirm `kubectl --kubeconfig .state/write-a-controller/kubeconfig get svccfg phoenix-break-1 -o jsonpath='{.metadata.deletionTimestamp} {.metadata.finalizers}'` shows a timestamp and `["wren.ledger.example/finalizer"]`, and `wren-service-registry` still has `phoenix-break-1`. Restart the operator and watch both the CR and its registry key disappear cleanly.
2. **Crash the active leader mid-flight:**
   Start two replicas in two terminals with `--leader-elect=true --leader-election-id wren-break-lease --leader-election-namespace default --lease-duration 4s --renew-deadline 3s --retry-period 1s`, using `--leader-election-identity replica-a --health-probe-bind-address 127.0.0.1:8081` for the first and `--leader-election-identity replica-b --health-probe-bind-address 127.0.0.1:8082` for the second. Check `kubectl --kubeconfig .state/write-a-controller/kubeconfig get lease wren-break-lease -o jsonpath='{.spec.holderIdentity}'`, hard-kill that replica with `kill -9 <pid>`, and time how many seconds it takes for the standby to acquire `wren-break-lease` and reconcile a newly applied `ServiceConfig`. Clean up the test CR and Lease afterward.

## Explain It

Record concise written answers in `work/write-a-controller/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why this design?** Why use a level-triggered reconciliation loop with informer watches instead of edge-triggered event handlers or a fixed polling loop?
2. **Finalizers vs `ownerReferences`:** Why does `wren-operator` use `ownerReferences` for `<name>-config` but a finalizer for `wren-service-registry`? What happens if a buggy finalizer fails forever?
3. **What breaks at 10x scale?** If Ledger grows to 5,000 `ServiceConfig` objects across 200 namespaces, identify the first three bottlenecks in this design (including the single shared `wren-service-registry` ConfigMap) and how you would redesign around them.
4. **Safe CRD and controller rollout:** How do you add a new required field or migrate `ServiceConfig` from `v1alpha1` to `v1` without breaking existing CRs or causing downtime?
5. **Rollback:** If a newly deployed `wren-operator` release starts corrupting `ConfigMap` data or thrashing `status` updates, what signals detect it first and how do you roll back safely?

### Go Engineering Questions
6. **Why Go fits Kubernetes controllers:** Which specific Go language and ecosystem properties make Go the default choice for Kubernetes operators and controllers?
7. **When not to use a custom Go controller:** Name two realistic scenarios at Ledger where writing a custom Go controller would be the wrong choice compared to existing platform tools (such as Crossplane, Kyverno, or Helm), and explain why.

### Predict, Try, Explain (`cnpa`, `kca`, `cnpe`)

Work through all three prompts against your live `kind` cluster before reading any reference notes (reference explanations and official Kubernetes documentation links live in `labs/write-a-controller/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **CRD CEL rules vs `ValidatingAdmissionPolicy` (`kca/fundamentals/admission-controllers`, `kca/writing-policies/cel`, `kca/install-config-upgrades/crds`):**
   - *Predict:* If you apply a `ServiceConfig` in `default` with `environment: prod`, `replicas: 1`, and `logLevel: debug`, it violates both a CRD CEL rule (`replicas >= 2`) and the `ValidatingAdmissionPolicy` (`logLevel != debug`). Which error message does `kube-apiserver` return, and why?
   - *Try:* Run `kubectl --kubeconfig .state/write-a-controller/kubeconfig apply --dry-run=server -f -` with that manifest and inspect the exact rejection error. Then fix `replicas: 2` (keeping `logLevel: debug`) and run `--dry-run=server` again.
   - *Explain:* Where do CRD CEL validation rules and `ValidatingAdmissionPolicy` sit in the Kubernetes admission pipeline, and when should a rule live in the CRD schema versus a `ValidatingAdmissionPolicy`?

2. **Finalizers vs `ownerReferences` (`cnpa/apis-provisioning/k8s-operator-pattern`, `cnpe/platform-apis/kubernetes-operators`):**
   - *Predict:* If you manually delete `wren-operator` and run `kubectl delete serviceconfig/<name> --wait=false`, what happens immediately to the `ServiceConfig` object, to `<name>-config`, and to `wren-service-registry`?
   - *Try:* Execute the sequence from Break It step 1 and inspect all three objects before and after restarting `wren-operator`.
   - *Explain:* Why can `ownerReferences` not replace a finalizer for external or shared state, and what operational risk do finalizers introduce during namespace deletion?

3. **Status subresource and `observedGeneration` (`cnpa/apis-provisioning/k8s-reconciliation-loop`, `cnpe/platform-apis/design-create-crds`):**
   - *Predict:* When `wren-operator` writes `status.conditions` via the `/status` subresource, does `metadata.generation` increment? What happens if a controller updates `status` unconditionally on every reconcile even when nothing changed?
   - *Try:* Watch `kubectl --kubeconfig .state/write-a-controller/kubeconfig get svccfg -w` while reconciling a `ServiceConfig`, and inspect `metadata.generation` vs `metadata.resourceVersion` vs `status.observedGeneration` before and after a `spec` change.
   - *Explain:* Why do production CRDs enable `subresources.status` and track `observedGeneration`?
