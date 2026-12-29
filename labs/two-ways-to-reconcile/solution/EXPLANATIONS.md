# Lab 22: Two Ways to Reconcile - Explanations

## 1. Declarative desired state and Kustomize overlays

Both Argo CD and Flux read the same Git repository (`phoenix-gitops`) as the single
source of truth. The `base/` directory defines the `phoenix-checkout` Deployment once,
and `overlays/argocd` and `overlays/flux` each override only `namespace` without
duplicating the base manifest. This satisfies the OpenGitOps Declarative and
Versioned-and-Immutable principles while keeping environment differences explicit.

## 2. How Argo CD and Flux split reconciliation responsibilities

Argo CD uses a single `Application` custom resource (`argoproj.io/v1alpha1`) that combines
source fetching (`argocd-repo-server`), manifest rendering (Kustomize), diffing, and
cluster application (`argocd-application-controller`). Automated reconciliation requires
explicit `syncPolicy.automated.prune: true` (delete resources removed from Git) and
`syncPolicy.automated.selfHeal: true` (revert out-of-band `kubectl` edits).

Flux splits source acquisition from manifest application across two composable controllers
and CRDs:
- `GitRepository` (`source.toolkit.fluxcd.io/v1`) fetched by `source-controller` into an
  immutable tarball artifact keyed by commit SHA.
- `Kustomization` (`kustomize.toolkit.fluxcd.io/v1`) reconciled by `kustomize-controller`,
  which builds the Kustomize overlay, performs server-side apply, tracks owned objects for
  garbage collection (`prune: true`), and waits for Deployment readiness (`wait: true`).

## 3. Drift detection and self-healing

When an operator scales `phoenix-checkout` out of band with `kubectl scale`, live cluster
state diverges from Git (state drift).
- Argo CD's application controller watches live cluster resources via informers, detects
  the replica mismatch against the cached desired manifest, and reapplies the Git state
  because `selfHeal: true` is enabled.
- Flux's `kustomize-controller` re-applies the Kustomization on its 10s `interval` using
  server-side apply (field manager `kustomize-controller`), resetting `spec.replicas` back
  to the value declared in Git.

## 4. Pull-based GitOps vs push-based CI/CD and rollback

Neither reconciler needs inbound cluster credentials in CI. A CI pipeline or engineer
only commits and pushes to the state store (Gitea); the in-cluster controllers pull the
new commit and converge both namespaces. Rolling back is a standard `git revert` commit
on `main` rather than running imperative `kubectl rollout undo`, preserving a complete,
immutable audit log in Git.

## 5. Suspending reconciliation during an incident

During a break-glass incident, mutating live resources while GitOps is active creates a
reconciliation fight where the controller reverts manual fixes. Both tools provide
explicit pause controls:
- In Flux, setting `spec.suspend: true` on the `Kustomization` halts reconciliation while
  leaving existing resources intact.
- In Argo CD, removing `spec.syncPolicy.automated` (or toggling selfHeal off) pauses
  automatic sync so `OutOfSync` drift is surfaced without overwriting emergency edits.
