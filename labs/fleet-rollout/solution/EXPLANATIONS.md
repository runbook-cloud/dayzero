# Reference Explanations: Multi-Cluster Wave Rollouts and GitOps Release Patterns

This file answers the **Predict, try, explain** prompts from `labs/fleet-rollout/README.md`.

## 1. Wave-Based Blast Radius Containment (`cgoa/patterns/deployment-and-release`)

### Why sequential waves beat simultaneous fleet-wide pushes
- Pushing a bad container image or misconfigured environment variable to all clusters simultaneously causes a 100% global outage before any health signal fires.
- Splitting the fleet into ordered waves (`canary: [ledger-staging]` -> `prod-us: [ledger-us-east]` -> `prod-eu: [ledger-eu-west]`) with a mandatory health gate between waves bounds the blast radius:
  - If a bad image fails to pull or crashes in Wave 0 (`ledger-staging`), `wren-rollout` halts immediately and never touches `ledger-us-east` or `ledger-eu-west`.
  - If a region-specific issue surfaces in Wave 1 (`ledger-us-east`), Wave 2 (`ledger-eu-west`) remains untouched while Wave 0 and Wave 1 roll back to their pre-rollout snapshots.

### Official documentation
- OpenGitOps Principles: https://opengitops.dev/
- Argo CD Progressive Syncs (ApplicationSet waves): https://argo-cd.readthedocs.io/en/stable/operator-manual/applicationset/Progressive-Syncs/

## 2. Imperative Rollback vs GitOps Continuous Reconciliation (`cgoa/patterns/deployment-and-release`)

### Why imperative rollbacks fight GitOps auto-sync
- In a push-based CLI like `wren-rollout`, rolling back means writing the previous `Deployment` spec directly to each affected cluster's API server.
- In a GitOps-managed cluster (Labs 9 and 22) where Argo CD or Flux continuously reconciles from a Git repository with auto-sync enabled, an imperative rollback via `kubectl rollout undo` or a CLI is immediately overwritten by the reconciler on its next sync cycle because Git still declares the broken revision.
- In GitOps, rollback is performed by reverting or advancing the desired state in Git (`git revert` or pinning the previous immutable image digest) so the reconciler converges every cluster cleanly to the last known good state.

### Official documentation
- Kubernetes Deployments (Rolling Updates and Rollbacks): https://kubernetes.io/docs/concepts/workloads/controllers/deployment/
- Flux Kustomization Dependencies (Ordered Waves): https://fluxcd.io/flux/components/kustomize/kustomizations/#kustomization-dependencies
