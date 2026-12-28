# Lab 8 Notes: Automated Canary and Blue-Green Rollouts (`safe-canary`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/safe-canary/README.md`.

## Context

- Why does Ledger use Argo Rollouts (`Canary` and `Blue-Green` with Prometheus `AnalysisTemplate` gates) instead of standard Kubernetes `Deployment` rolling updates for `phoenix-*` releases?
- When is Canary a better fit than Blue-Green, and when is Blue-Green preferred?

## Decision

- How did you structure your `AnalysisTemplate` PromQL query, `successCondition`, `failureLimit`, Canary step weights, and Blue-Green `prePromotionAnalysis`?
- Why did you choose your measurement interval and sample count?

## Options rejected

- What alternative designs did you consider (for example manual-only promotion without automated metric analysis, standard `Deployment` RollingUpdate, or skipping `prePromotionAnalysis` on Blue-Green) and why did you reject them?

## Failure modes

- What happens during a Canary rollout when the new revision emits 80% 5xx errors?
- What happens during a Blue-Green rollout when `prePromotionAnalysis` fails against `previewService`?
- What happens if Prometheus is temporarily unreachable during an `AnalysisRun` (`inconclusiveLimit`)?

## What I would change at 10x scale

- How does Ledger combine Argo Rollouts with a traffic router (Istio VirtualService / Gateway API in Lab 24) for true fine-grained percentage traffic splitting instead of replica-ratio splitting?
- How do progressive delivery rollouts integrate cleanly with GitOps (Argo CD / Flux) so an automatic abort does not fight GitOps auto-sync?
