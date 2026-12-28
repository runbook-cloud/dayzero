# Reference Explanations: OpenGitOps Principles, Argo CD Self-Heal, Prune, and Sync Waves

This file answers the **Predict, try, explain** prompts from `labs/gitops-from-zero/README.md`.

## 1. Self-Heal vs Prune and Continuous Reconciliation (`capa/argocd/synchronize-applications`, `cgoa/terminology/state-drift`, `cgoa/principles/continuously-reconciled`)

### How `selfHeal` and `prune` solve different failure modes
- **`selfHeal: true`** corrects **live-cluster drift**: when an engineer manually edits or scales a Deployment (`kubectl scale deploy/phoenix-api --replicas=3`) without changing Git, Argo CD detects the diff between actual cluster state and desired Git state and automatically converges the cluster back to Git (`replicas: 1`).
- **`prune: true`** handles **deleted manifests**: when a resource (such as `ConfigMap/phoenix-temp-flag`) is removed from Git, Argo CD deletes the orphaned object from the cluster. Without `prune: true`, deleted manifests linger indefinitely as stale resources (`OutOfSync` with `RequiresPruning`).
- Together, `selfHeal` + `prune` enforce OpenGitOps Principle 4 (Continuously Reconciled): the Git repository is the single source of truth for both creation/updates and deletions.

### Official documentation
- Argo CD Automated Sync Policy (`prune` and `selfHeal`): https://argo-cd.readthedocs.io/en/stable/user-guide/auto_sync/
- OpenGitOps Principles: https://opengitops.dev/

## 2. Sync Waves and Kustomize Multi-Environment Overlays (`capa/argocd/reconciliation-patterns`, `cgoa/patterns/deployment-and-release`, `cnpa/continuous-delivery/gitops-for-app-environments`)

### Ordering resources and promoting across environments
- Adding `argocd.argoproj.io/sync-wave: "-1"` to `ConfigMap/phoenix-api-config` instructs Argo CD to apply and wait for the ConfigMap before applying wave `0` (`Deployment/phoenix-api`), preventing startup failures when a pod depends on a ConfigMap or CRD being present first.
- Directory-per-environment Kustomize overlays (`overlays/staging`, `overlays/prod`) on a single `main` branch avoid long-lived environment branch merge conflicts and make promoting a release from staging to prod a clean, reviewable diff in one commit.

### Official documentation
- Argo CD Sync Phases and Waves: https://argo-cd.readthedocs.io/en/stable/user-guide/sync-waves/
- Kustomize Overlays: https://kubectl.docs.kubernetes.io/references/kustomize/glossary/#overlay

## 3. GitOps Rollback via `git revert` (`cgoa/terminology/rollback`, `cgoa/principles/versioned-and-immutable`)

### Why `git revert` beats `kubectl rollout undo`
- With `selfHeal: true`, running `kubectl rollout undo` only mutates live cluster state; Argo CD immediately reverts the undo back to the broken commit on `main`.
- Running `git revert <bad-sha>` creates a new immutable commit restoring the previous desired state in Git, preserving a full audit trail while Argo CD converges the cluster cleanly to `v1.0.0`.

### Official documentation
- Argo CD Architecture and Declarative Setup: https://argo-cd.readthedocs.io/en/stable/operator-manual/declarative-setup/
