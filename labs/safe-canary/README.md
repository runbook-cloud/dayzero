# Lab 8: Run Automated Canary and Blue-Green Rollouts with Argo Rollouts (`safe-canary`)

## Situation

Ledger's `phoenix-*` services deploy dozens of times per day. Standard Kubernetes `Deployment` rolling updates only check container readiness probes; they happily roll out a release that boots cleanly while returning 500 errors on 80% of live traffic. Ledger's platform team needs progressive delivery with automated metric-driven rollback using Argo Rollouts (`v1.11.0`) and Prometheus (`v3.17.0`).

Your task is to build both a **Canary** Rollout (`phoenix-canary`) and a **Blue-Green** Rollout (`phoenix-bluegreen`) gated by a reusable Prometheus `AnalysisTemplate` (`phoenix-success-rate`) that automatically promotes healthy releases and aborts and rolls back degraded releases.

**Environment and simulation disclosure:**
- `make up LAB=safe-canary` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running Argo Rollouts `v1.11.0` (Helm chart `2.44.2`, dashboard disabled), Prometheus `v3.17.0`, a reusable `phoenix-app-code` ConfigMap (HTTP server driven by `APP_VERSION` and `ERROR_RATE` env vars exposing `/healthz`, `/`, and `/metrics`), and `phoenix-traffic-gen` (continuous background traffic against stable/canary/active/preview Services). All images are pinned to verified multi-arch digests and `~/.kube/config` is never touched.
- Because there is no ingress controller or service mesh in this lab, Canary weights operate via replica ratio (`replicas: 2`, `setWeight: 50` = 1 canary pod + 1 stable pod) with dedicated `canaryService` / `stableService` endpoints, and Blue-Green operates via `activeService` / `previewService` selector switching. Fine-grained L7 traffic shifting with Istio is covered in Lab 24.
- **Measured memory:** ~907 MiB total for the `kind` container running Argo Rollouts `v1.11.0`, Prometheus `v3.17.0`, `phoenix-traffic-gen`, and both Canary and Blue-Green Rollout pods (via `docker stats --no-stream`), measured on Apple Silicon macOS (`arm64`) with Colima (`linux/arm64`, Docker 29.2.1); `lab.yaml` budgets `ram_gb: 2` for headroom.

## Build

Author your Argo Rollouts manifests inside `work/safe-canary/manifests/` and apply them via `work/safe-canary/apply.sh`:

### 1. Prometheus `AnalysisTemplate` (`manifests/analysis-template.yaml`)

Create `argoproj.io/v1alpha1` `AnalysisTemplate` named `phoenix-success-rate` in namespace `rollouts`:

- Accepts argument `job`.
- Queries Prometheus at `http://prometheus.rollouts.svc.cluster.local:9090` for the 10-second HTTP 200 success ratio on `phoenix_rollout_requests_total{job="{{args.job}}"}`.
- Uses `initialDelay: 10s`, `interval: 4s`, `count: 2`, `failureLimit: 1`, and `successCondition: len(result) > 0 && result[0] >= 0.95`.

### 2. Canary Rollout (`manifests/canary-rollout.yaml`)

In namespace `rollouts`, create Services `phoenix-canary-stable` and `phoenix-canary-canary` (port `8080`) and `Rollout/phoenix-canary` (`replicas: 2`):

- Runs `docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e` mounting `phoenix-app-code` at `/app` with `APP_NAME=phoenix-canary`, `APP_VERSION=v1`, `ERROR_RATE=0.0`, and `/healthz` readiness probe.
- Uses `strategy.canary` with `stableService: phoenix-canary-stable`, `canaryService: phoenix-canary-canary`, and steps:
  1. `setWeight: 50`
  2. `analysis` invoking `phoenix-success-rate` with `job=phoenix-canary-canary`
  3. `setWeight: 100`

### 3. Blue-Green Rollout (`manifests/bluegreen-rollout.yaml`)

In namespace `rollouts`, create Services `phoenix-bluegreen-active` and `phoenix-bluegreen-preview` (port `8080`) and `Rollout/phoenix-bluegreen` (`replicas: 1`):

- Runs the same `phoenix-app-code` container with `APP_NAME=phoenix-bluegreen`, `APP_VERSION=v1`, `ERROR_RATE=0.0`.
- Uses `strategy.blueGreen` with `activeService: phoenix-bluegreen-active`, `previewService: phoenix-bluegreen-preview`, `autoPromotionEnabled: true`, and `prePromotionAnalysis` invoking `phoenix-success-rate` with `job=phoenix-bluegreen-preview`.

## Acceptance Criteria

Run `make check LAB=safe-canary` to execute the black-box acceptance suite in `labs/safe-canary/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_ArgoRolloutsAndBaselineHealthy`: Argo Rollouts controller is available, `AnalysisTemplate/phoenix-success-rate` exists, and both `phoenix-canary` and `phoenix-bluegreen` are `Healthy`.
2. `Test02_CanaryHealthyPromotionWithAnalysis`: Updating `phoenix-canary` to `v2-good` (`ERROR_RATE=0.0`) creates a `Successful` `AnalysisRun` and promotes `phoenix-canary` to `Healthy`.
3. `Test03_CanaryAutoAbortAndRollbackOnErrors`: Updating `phoenix-canary` to `v3-bad` (`ERROR_RATE=0.8`) fails its `AnalysisRun`, automatically aborts (`Degraded`, `abort: true`) while preserving the `v2-good` stable ReplicaSet, and recovers cleanly when restored to `v2-good`.
4. `Test04_BlueGreenPrePromotionAnalysisAndSwitch`: Updating `phoenix-bluegreen` to `v2-bg` (`ERROR_RATE=0.0`) passes `prePromotionAnalysis` and switches `phoenix-bluegreen-active`'s selector hash cleanly.
5. `Test05_BlueGreenAbortsBadPreview`: Updating `phoenix-bluegreen` to `v3-bg-bad` (`ERROR_RATE=0.8`) fails `prePromotionAnalysis`, aborts (`Degraded`), and never switches `phoenix-bluegreen-active` away from `v2-bg`.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: Prometheus `AnalysisTemplate` and Canary Rollout (60-90 min)
- Author `manifests/analysis-template.yaml` and `manifests/canary-rollout.yaml`, apply them, and watch a healthy promotion (`v2-good`) and an automated abort (`v3-bad`).
- Verify with `make check LAB=safe-canary TEST='Test01|Test02|Test03'`.

### Milestone 2: Blue-Green Rollout with `prePromotionAnalysis` (60-90 min)
- Author `manifests/bluegreen-rollout.yaml` with `activeService`, `previewService`, and `prePromotionAnalysis`, and verify both healthy cutover and zero-impact preview abort.
- Verify the full suite with `make check LAB=safe-canary`.

## Break It

After all acceptance tests pass, inject these two failures against your running cluster and record what you observe in `work/safe-canary/NOTES.md`:

1. **Trigger a bad Canary release and inspect `AnalysisRun` measurements:**
   Patch `phoenix-canary` to `ERROR_RATE=0.8` (`APP_VERSION=v9-bad`), watch `kubectl --kubeconfig .state/safe-canary/kubeconfig -n rollouts get rollout,analysisrun -w`, and inspect the failed `AnalysisRun` (`kubectl --kubeconfig .state/safe-canary/kubeconfig -n rollouts get analysisrun -o yaml`) to see the exact Prometheus measurement value that triggered the abort. Restore `ERROR_RATE=0.0` (`APP_VERSION=v2-good`) afterward.
2. **Trigger a bad Blue-Green preview and verify zero production cutover:**
   Record `kubectl --kubeconfig .state/safe-canary/kubeconfig -n rollouts get svc phoenix-bluegreen-active -o jsonpath='{.spec.selector.rollouts-pod-template-hash}'`, patch `phoenix-bluegreen` to `ERROR_RATE=0.8` (`APP_VERSION=v9-bg-bad`), wait for `Degraded`, and verify `phoenix-bluegreen-active` still holds the exact same hash while `phoenix-bluegreen-preview` points to the failed revision. Restore `v2-bg` (`ERROR_RATE=0.0`) afterward.

## Explain It

Record concise written answers in `work/safe-canary/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Canary vs Blue-Green:** When should Ledger pick Canary versus Blue-Green for a `phoenix-*` service (consider stateless APIs vs schema migrations, peak compute cost, and rollback speed)?
2. **Readiness probes vs `AnalysisTemplate`:** Why did `v3-bad` pass Kubernetes readiness probes yet get aborted by Argo Rollouts?
3. **Inconclusive analysis:** What should happen if Prometheus is down during a rollout (`inconclusiveLimit`, fail-open vs fail-closed)?
4. **Traffic splitting limits:** Why is replica-ratio Canary splitting coarse at 2 replicas, and how do Istio / Gateway API traffic routers enable 1% -> 5% -> 25% -> 100% splits?
5. **GitOps feedback loop:** If Argo CD is syncing `phoenix-canary` from Git and Argo Rollouts aborts a bad release, what does Argo CD show and what must the engineer or automation do next?

### Predict, Try, Explain (`capa`, `cgoa`, `cnpe`, `pca`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations and official Argo Rollouts documentation links live in `labs/safe-canary/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Blue-Green blast radius (`capa/rollouts/progressive-strategies`, `cnpe/gitops-cd/progressive-delivery`):**
   - *Predict:* When `v3-bg-bad` (`ERROR_RATE=0.8`) is applied to `phoenix-bluegreen`, does any traffic hitting `phoenix-bluegreen-active` ever receive a `500` error?
   - *Try:* Execute Break It step 2 and compare `phoenix-bluegreen-active` vs `phoenix-bluegreen-preview` selectors before and after abort.
   - *Explain:* How does `prePromotionAnalysis` differ from Canary step analysis in terms of user exposure and resource overhead?

2. **Metric-gated feedback loops (`capa/rollouts/analysis-template-and-run`, `cgoa/terminology/feedback-loop`, `pca/promql/rates-and-derivatives`):**
   - *Predict:* Why does `phoenix-success-rate` set `initialDelay: 10s` alongside a `10s` `rate()` window, and what could go wrong if `initialDelay` were `0s`?
   - *Try:* Inspect the `status.metricResults` timestamps and values on a completed `AnalysisRun` (`kubectl --kubeconfig .state/safe-canary/kubeconfig -n rollouts get analysisrun -o yaml`).
   - *Explain:* How do `AnalysisTemplate` and `AnalysisRun` implement a closed feedback loop in progressive delivery?
