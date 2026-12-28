# Lab 9: Build a Multi-Environment GitOps Delivery Workflow with Argo CD (`gitops-from-zero`)

## Situation

Ledger's `phoenix-api` team previously deployed to `phoenix-staging` and `phoenix-prod` by running `kubectl apply` from CI scripts and laptops. Manual hotfixes drifted from Git, deleted resources lingered in clusters, and CI runners held broad cluster-admin write credentials.

Your task is to build a complete pull-based GitOps workflow using Argo CD (`v3.6.7`) and a local in-cluster Gitea Git repository (`ledger/phoenix-gitops`) with Kustomize base + environment overlays, `AppProject` blast-radius boundaries, sync waves, automated `selfHeal` and `prune`, and Git-based promotion and `git revert` rollback.

**Environment and simulation disclosure:**
- `make up LAB=gitops-from-zero` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running an in-cluster Gitea `v28.5.0-rootless` Git server (SQLite, pre-initialized with user `ledger` and public repo `ledger/phoenix-gitops`) and non-HA Argo CD `v3.6.7` (Helm chart `10.20.14`, Dex/Notifications/ApplicationSet disabled, `timeout.reconciliation=10s`). All images are pinned to verified multi-arch digests and zero external GitHub accounts or credentials are used.
- Local Git connection details (`GIT_PORT`, `GIT_REPO_URL`, `GIT_CLUSTER_URL`) are written to `.state/gitops-from-zero/ports.env` (`0600`), and `~/.kube/config` is never touched.
- **Measured memory:** ~1.39 GiB total for the `kind` container running Gitea `v28.5.0-rootless`, non-HA Argo CD `v3.6.7`, and both `phoenix-staging` and `phoenix-prod` workloads (via `docker stats --no-stream`), measured on Apple Silicon macOS (`arm64`) with Colima (`linux/arm64`, Docker 29.2.1); `lab.yaml` budgets `ram_gb: 3` for headroom.

## Build

Author your GitOps repository manifests and Argo CD resources inside `work/gitops-from-zero/` and apply them via `work/gitops-from-zero/apply.sh`:

### 1. Kustomize GitOps Repository (`repo/`)

Create a Kustomize base and two overlays and push them to `main` on `GIT_REPO_URL` (from `${DAYZERO_STATE_DIR}/ports.env`):

- `repo/base/`:
  - `ConfigMap/phoenix-api-config` with annotation `argocd.argoproj.io/sync-wave: "-1"` and data `APP_ENV`, `RELEASE_VERSION`.
  - `Deployment/phoenix-api` running `registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a` with `envFrom` referencing `phoenix-api-config`.
- `repo/overlays/staging/kustomization.yaml`: patches `replicas: 1`, `APP_ENV: staging`, `RELEASE_VERSION: v1.0.0`.
- `repo/overlays/prod/kustomization.yaml`: patches `replicas: 2`, `APP_ENV: prod`, `RELEASE_VERSION: v1.0.0`.

### 2. Argo CD Project and Applications (`argocd/`)

- `argocd/project.yaml`: `AppProject/phoenix` in namespace `argocd` restricting `sourceRepos` to `http://gitea.gitops-git.svc.cluster.local:3000/ledger/*` and `destinations` to namespaces `phoenix-staging` and `phoenix-prod` on `https://kubernetes.default.svc` (with `Namespace` in `clusterResourceWhitelist`).
- `argocd/applications.yaml`: `Application/phoenix-staging` (`path: overlays/staging`, `namespace: phoenix-staging`) and `Application/phoenix-prod` (`path: overlays/prod`, `namespace: phoenix-prod`), both in project `phoenix`, pointing at `http://gitea.gitops-git.svc.cluster.local:3000/ledger/phoenix-gitops.git` (`targetRevision: main`), with `syncPolicy.automated: {prune: true, selfHeal: true}` and `syncOptions: [CreateNamespace=true]`.

## Acceptance Criteria

Run `make check LAB=gitops-from-zero` to execute the black-box acceptance suite in `labs/gitops-from-zero/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_AppProjectAndApplicationsSyncedHealthy`: `AppProject/phoenix`, `Application/phoenix-staging` (`1` replica, `APP_ENV=staging`), and `Application/phoenix-prod` (`2` replicas, `APP_ENV=prod`) are `Synced` and `Healthy`, and `phoenix-api-config` carries `argocd.argoproj.io/sync-wave: "-1"`.
2. `Test02_SelfHealRevertsManualDrift`: Manually scaling `phoenix-staging/phoenix-api` to `3` replicas is automatically reverted back to `1` by Argo CD `selfHeal`.
3. `Test03_GitCommitPromotesRelease`: Pushing a Git commit updating `overlays/staging` to `v1.1.0` converges `phoenix-staging/phoenix-api-config` to `v1.1.0` while leaving `phoenix-prod` at `v1.0.0`.
4. `Test04_PruneRemovesDeletedResource`: Adding a `ConfigMap/phoenix-temp-flag` in Git creates it in `phoenix-staging`, and deleting it in Git causes Argo CD `prune` to delete it from the cluster.
5. `Test05_GitRevertRollback`: Running `git revert` on the `v1.1.0` commit and pushing rolls `phoenix-staging/phoenix-api-config` cleanly back to `v1.0.0`.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: Kustomize Overlays, Local Git Push, and Argo CD Applications (60-90 min)
- Build `repo/base`, `repo/overlays/staging`, and `repo/overlays/prod` with `sync-wave: "-1"` on `phoenix-api-config` and push to Gitea.
- Author `argocd/project.yaml` and `argocd/applications.yaml` and verify `Synced` + `Healthy`.
- Verify with `make check LAB=gitops-from-zero TEST='Test01'`.

### Milestone 2: Self-Heal Drift Correction, Prune, and Git Rollback (60-90 min)
- Enable `prune: true` and `selfHeal: true`, test manual drift reversion, resource pruning, and `git revert` rollback.
- Verify the full suite with `make check LAB=gitops-from-zero`.

## Break It

After all acceptance tests pass, inject these two scenarios against your cluster and record what you observe in `work/gitops-from-zero/NOTES.md`:

1. **Inject manual drift and watch `selfHeal` win:**
   Run `kubectl --kubeconfig .state/gitops-from-zero/kubeconfig -n phoenix-staging scale deployment/phoenix-api --replicas=4` and watch `kubectl --kubeconfig .state/gitops-from-zero/kubeconfig -n phoenix-staging get deploy phoenix-api -w` for 15 seconds until Argo CD reverts it back to `1`.
2. **Test `AppProject` destination guardrails:**
   Try creating a temporary `Application` in project `phoenix` targeting namespace `kube-system` and confirm Argo CD rejects syncing it because `kube-system` is not in `AppProject/phoenix`'s `destinations`. Delete the temporary Application afterward.

## Explain It

Record concise written answers in `work/gitops-from-zero/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Pull vs push:** Why is pull-based GitOps (Argo CD pulling from Git) more secure than CI pipelines running `kubectl apply` with cluster credentials?
2. **Directory overlays vs branches:** Why do most Kubernetes teams prefer Kustomize directory overlays (`overlays/staging`, `overlays/prod`) on `main` over long-lived `staging` and `prod` Git branches?
3. **`selfHeal` vs `prune` risks:** When can `prune: true` cause an accidental production outage (for example a misconfigured Kustomize path or empty directory), and how do you guard against it?
4. **Imperative rollback trap:** Why does `kubectl rollout undo` fail when Argo CD `selfHeal: true` is active, and how do you roll back properly?
5. **What breaks at 10x scale?** At 200 services and 20 clusters, what changes in Argo CD architecture (sharding `application-controller`, ApplicationSets, webhook-driven sync instead of polling, repo-server scaling)?

### Predict, Try, Explain (`capa`, `cgoa`, `cnpa`, `cnpe`)

Work through all three prompts against your live Argo CD cluster before reading any reference notes (reference explanations and official Argo CD/OpenGitOps documentation links live in `labs/gitops-from-zero/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **`selfHeal` vs `prune` (`capa/argocd/synchronize-applications`, `cgoa/terminology/state-drift`):**
   - *Predict:* If `selfHeal: true` and `prune: false`, what happens when you manually scale `phoenix-api` to 4 replicas versus when you delete a ConfigMap file from Git?
   - *Try:* Execute Break It step 1 and compare with `Test04_PruneRemovesDeletedResource`.
   - *Explain:* Why are both `selfHeal` and `prune` needed to keep cluster state strictly equal to Git?

2. **Sync waves (`capa/argocd/reconciliation-patterns`):**
   - *Predict:* Why does `phoenix-api-config` carry `argocd.argoproj.io/sync-wave: "-1"` while `Deployment/phoenix-api` has no sync-wave annotation (default `0`)?
   - *Try:* Inspect `kubectl --kubeconfig .state/gitops-from-zero/kubeconfig -n argocd get app phoenix-staging -o yaml` and check the `sync` operation phase and resource order.
   - *Explain:* How do Argo CD sync phases (`PreSync`, `Sync`, `PostSync`) and integer sync waves order dependent resources?

3. **GitOps rollback (`cgoa/terminology/rollback`, `cgoa/principles/versioned-and-immutable`):**
   - *Predict:* Why does `git revert` preserve a better compliance and incident audit trail than `git reset --hard` + `git push --force`?
   - *Try:* Clone `GIT_REPO_URL` from `.state/gitops-from-zero/ports.env` and inspect `git log --oneline` after running `make check LAB=gitops-from-zero`.
   - *Explain:* How does immutable Git history satisfy OpenGitOps Principle 2 (Versioned and Immutable)?
