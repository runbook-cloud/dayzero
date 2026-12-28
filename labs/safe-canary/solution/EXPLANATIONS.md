# Reference Explanations: Argo Rollouts Canary, Blue-Green, AnalysisTemplate, and Rollback

This file answers the **Predict, try, explain** prompts from `labs/safe-canary/README.md`.

## 1. Canary vs Blue-Green Strategies (`capa/rollouts/progressive-strategies`, `cgoa/patterns/progressive-delivery`, `cnpe/gitops-cd/progressive-delivery`)

### How each strategy shifts traffic and limits blast radius
- **Canary (`strategy.canary`):** Incrementally shifts a subset of traffic/replicas (`setWeight: 50` -> `analysis` -> `setWeight: 100`) to the new revision while `stableService` continues serving the existing stable ReplicaSet. If `AnalysisRun` fails (`success-rate < 0.95`), Argo Rollouts aborts (`status.phase: Degraded`, `status.abort: true`), scales the canary ReplicaSet down, and routes 100% of traffic back to the stable ReplicaSet automatically.
- **Blue-Green (`strategy.blueGreen`):** Spins up a full parallel ReplicaSet behind `previewService` while 100% of production traffic stays on `activeService`. `prePromotionAnalysis` validates `previewService` before `activeService` ever switches its `rollouts-pod-template-hash` selector. If `prePromotionAnalysis` fails, production users on `activeService` experience zero impact.
- **Trade-off:** Blue-Green requires 2x peak compute capacity during a release and gives an instantaneous cutover/rollback, whereas Canary uses less peak capacity and exposes a controlled slice of real production traffic before full promotion.

### Official documentation
- Argo Rollouts Canary Strategy: https://argo-rollouts.readthedocs.io/en/stable/features/canary/
- Argo Rollouts Blue-Green Strategy: https://argo-rollouts.readthedocs.io/en/stable/features/bluegreen/

## 2. `AnalysisTemplate`, `AnalysisRun`, and Feedback Loops (`capa/rollouts/analysis-template-and-run`, `cgoa/terminology/feedback-loop`, `pca/promql/rates-and-derivatives`)

### Why `AnalysisTemplate` separates policy from rollout definitions
- An `AnalysisTemplate` is a reusable metric-gate specification (Prometheus query, `initialDelay`, `interval`, `count`, `failureLimit`, `successCondition`). Each rollout step or `prePromotionAnalysis` instantiates an immutable `AnalysisRun` object recording every measurement result for auditability.
- Using `rate(phoenix_rollout_requests_total{job="{{args.job}}",code="200"}[10s]) / rate(phoenix_rollout_requests_total{job="{{args.job}}"}[10s])` with `initialDelay: 10s` ensures Prometheus has fresh samples exclusively from the new revision before judging `result[0] >= 0.95`.
- Because `status.abort` is automated by the controller, the feedback loop closes without human intervention; in GitOps (Labs 9 and 22), the operator then reverts the bad Git commit so desired state in Git matches the stable revision.

### Official documentation
- Argo Rollouts Analysis & Progressive Delivery: https://argo-rollouts.readthedocs.io/en/stable/features/analysis/
