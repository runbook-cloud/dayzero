# Lab 22: Two Ways to Reconcile

## Situation

Ledger is standardizing continuous delivery for `phoenix-checkout` on pull-based GitOps.
Platform engineering has not yet chosen between Argo CD and Flux. Before committing to one
reconciler across all clusters, you have been asked to deploy the same Kustomize repository
side by side into two isolated namespaces on one cluster: `phoenix-argocd` reconciled by
Argo CD and `phoenix-flux` reconciled by Flux.

Both reconcilers must watch the same in-cluster Git repository (`phoenix-gitops` in Gitea),
converge automatically without push credentials from CI, self-heal manual out-of-band drift,
and roll out a single Git commit to both namespaces.

## Build

Start the lab environment and copy the starter workspace:

```bash
make up LAB=two-ways-to-reconcile
```

Provisioning starts a single-node `kind` cluster running:
- In-cluster Gitea (`gitops-git` namespace, reachable from the cluster at
  `http://gitea.gitops-git.svc.cluster.local:3000/ledger/phoenix-gitops.git`)
- Argo CD (`argocd` namespace, 10s reconciliation interval)
- Flux (`flux-system` namespace, `source-controller` and `kustomize-controller`)
- Target namespaces `phoenix-argocd` and `phoenix-flux`

Edit the starter files in `work/two-ways-to-reconcile/`:
1. `gitops-repo/base/deployment.yaml`: define the `phoenix-checkout` Deployment with
   `replicas: 1`, `APP_VERSION: "v1"`, a readiness probe on port `8080`, and the pinned
   `python:3.13-alpine` image.
2. `gitops-repo/overlays/argocd/kustomization.yaml` and
   `gitops-repo/overlays/flux/kustomization.yaml`: set `namespace: phoenix-argocd` and
   `namespace: phoenix-flux` respectively, referencing `../../base`.
3. `manifests/argocd-app.yaml`: configure the `Application/phoenix-argocd` in `argocd`
   pointing to `overlays/argocd` on branch `main` with `syncPolicy.automated.prune: true`
   and `syncPolicy.automated.selfHeal: true`.
4. `manifests/flux-sync.yaml`: configure `GitRepository/phoenix-gitops` (`interval: 10s`)
   and `Kustomization/phoenix-flux` (`interval: 10s`, `path: ./overlays/flux`,
   `prune: true`, `wait: true`, `targetNamespace: phoenix-flux`) in `flux-system`.

Apply your work and run the acceptance suite:

```bash
make check LAB=two-ways-to-reconcile
```

Resource footprint: measured peak `~1.55 GiB` container memory on the single-node `kind`
cluster running Gitea, Argo CD, Flux (`source-controller` and `kustomize-controller`),
and both `phoenix-checkout` Deployments (`docker stats --no-stream` on Apple Silicon
macOS with Colima after both reconcilers converged).

## Acceptance Criteria

`make check LAB=two-ways-to-reconcile` passes when:
1. Argo CD `Application/phoenix-argocd` reports `Synced` and `Healthy` with automated
   `prune` and `selfHeal` enabled, and Flux `GitRepository/phoenix-gitops` and
   `Kustomization/phoenix-flux` both report `Ready=True` with `prune: true`.
2. Both `phoenix-argocd/phoenix-checkout` and `phoenix-flux/phoenix-checkout` are ready
   with `replicas: 1` and `APP_VERSION=v1`.
3. Out-of-band drift (`kubectl scale --replicas=3`) on both Deployments is automatically
   reverted back to `1` replica by each reconciler without manual intervention.
4. A single Git commit updating `APP_VERSION` from `v1` to `v2` on `main` is pulled and
   reconciled into both `phoenix-argocd` and `phoenix-flux` automatically.

## Milestones

1. **Declarative Kustomize overlays:** Verify locally that both overlays render cleanly
   into their respective namespaces:
   ```bash
   kubectl kustomize work/two-ways-to-reconcile/gitops-repo/overlays/argocd
   kubectl kustomize work/two-ways-to-reconcile/gitops-repo/overlays/flux
   ```
2. **Initial sync:** Push `gitops-repo/` to Gitea and apply both reconciler manifests, then
   inspect sync status:
   ```bash
   KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
     kubectl -n argocd get application phoenix-argocd
   KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
     kubectl -n flux-system get gitrepositories,kustomizations
   ```
3. **Drift self-healing and Git rollout:** Confirm both namespaces self-heal manual edits
   and converge on new commits to `main`.

## Break It

### 1. Introduce manual state drift and watch both reconcilers self-heal

Scale `phoenix-checkout` out of band in both namespaces and observe how quickly each
reconciler restores `replicas: 1`:

```bash
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n phoenix-argocd scale deployment/phoenix-checkout --replicas=3
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n phoenix-flux scale deployment/phoenix-checkout --replicas=3
sleep 15
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n phoenix-argocd get deployment phoenix-checkout
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n phoenix-flux get deployment phoenix-checkout
```

Argo CD detects live resource changes via Kubernetes informers and reverts almost
immediately; Flux reverts on its 10s reconciliation interval via server-side apply.

### 2. Suspend Flux reconciliation for an emergency hotfix

Pause Flux reconciliation, scale `phoenix-flux/phoenix-checkout` to `2`, verify drift
persists while suspended, then resume and watch Flux restore `1`:

```bash
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n flux-system patch kustomization phoenix-flux --type=merge -p '{"spec":{"suspend":true}}'
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n phoenix-flux scale deployment/phoenix-checkout --replicas=2
sleep 12
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n phoenix-flux get deployment phoenix-checkout
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n flux-system patch kustomization phoenix-flux --type=merge -p '{"spec":{"suspend":false}}'
sleep 15
KUBECONFIG=.state/two-ways-to-reconcile/kubeconfig \
  kubectl -n phoenix-flux get deployment phoenix-checkout
```

## Explain It

Answer these in `work/two-ways-to-reconcile/NOTES.md` before finishing:

1. **Predict-Try-Explain (OpenGitOps principles):** Which of the four OpenGitOps principles
   (Declarative, Versioned and Immutable, Pulled Automatically, Continuously Reconciled)
   would break if CI ran `kubectl apply` directly against the cluster instead of committing
   to Gitea?
2. **Predict-Try-Explain (Argo CD vs Flux architecture):** Argo CD models deployment with
   one `Application` CRD, whereas Flux splits `GitRepository` and `Kustomization` across
   two controllers. What operational trade-off does this create for multi-tenant clusters,
   RBAC, and troubleshooting?
3. **Predict-Try-Explain (Prune and self-heal):** What happens if you delete a manifest from
   Git when `prune: false` vs `prune: true`? Why are `prune` and `selfHeal` disabled by
   default in Argo CD?
4. **Predict-Try-Explain (Rollback and feedback loops):** If a bad commit breaks
   `phoenix-checkout` in both namespaces, why does `kubectl rollout undo` fail as a
   permanent fix under GitOps, and how should rollback be performed instead?

When done, tear down the environment:

```bash
make down LAB=two-ways-to-reconcile
```
