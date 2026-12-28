# Lab 10: Fair-Share Multi-Tenant GPU Queues and Preemption with Kueue (`share-the-gpus`)

## Situation

Ledger's `team-payments` and `team-risk` share a pool of 8 H100 GPUs across 4 GPU nodes (`kwok-gpu-1` through `kwok-gpu-4`, 2 GPUs each). With static Kubernetes `ResourceQuota` alone, `team-risk`'s 4 GPUs sit idle overnight while `team-payments` jobs wait; yet letting `team-payments` freely consume all 8 GPUs without preemption blocks `team-risk` from running urgent fraud-model retraining during peak hours.

Your task is to configure Kueue (`v0.21.2`, `kueue.x-k8s.io/v1beta2`) with a shared `ResourceFlavor`, two team `ClusterQueue`s in a common cohort (`ledger-gpu-cohort`), namespaced `LocalQueue`s, `WorkloadPriorityClass` tiers, and preemption policies so idle GPUs are borrowed automatically and reclaimed immediately when the owning team needs them.

**Environment and simulation disclosure:**
- `make up LAB=share-the-gpus` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running KWOK `v0.8.0` (4 simulated GPU nodes advertising `nvidia.com/gpu: 2` each = 8 GPUs total) and Kueue `v0.21.2` (OCI Helm chart `0.21.2`, built-in certificate management). All images are pinned to verified multi-arch digests and `~/.kube/config` is never touched.
- GPUs and GPU nodes are simulated via KWOK (`gpu-pool: h100`, taint `kwok.x-k8s.io/node=fake:NoSchedule`) so Kueue's real admission, cohort borrowing, and preemption controllers run with zero physical GPU hardware.
- **Measured memory:** `~864 MiB` peak (`825.6 MiB` baseline after provisioning, `849 MiB` after acceptance tests, `864.2 MiB` under active cohort borrowing and preemption load), measured via `docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'` on the `kind` control-plane container on Apple Silicon macOS with Colima (fits comfortably within the 2 GiB budget).

## Build

Author your Kueue `kueue.x-k8s.io/v1beta2` topology inside `work/share-the-gpus/manifests/kueue-topology.yaml` and apply it via `work/share-the-gpus/apply.sh`:

1. **Namespaces:** `team-payments` and `team-risk`.
2. **`WorkloadPriorityClass` (`kueue.x-k8s.io/v1beta2`):**
   - `low-priority` (`value: 100`)
   - `high-priority` (`value: 1000`)
3. **`ResourceFlavor` (`kueue.x-k8s.io/v1beta2`):**
   - `h100-flavor` matching `nodeLabels: {gpu-pool: h100}` and tolerating `kwok.x-k8s.io/node:NoSchedule`.
4. **`ClusterQueue`s (`kueue.x-k8s.io/v1beta2`):**
   - `team-payments-cq` and `team-risk-cq`, both with `cohortName: ledger-gpu-cohort`, `namespaceSelector: {}`, `preemption: {reclaimWithinCohort: Any, withinClusterQueue: LowerPriority}`, and `h100-flavor` `nominalQuota` of `cpu: "16"`, `memory: 32Gi`, and `nvidia.com/gpu: "4"`.
5. **`LocalQueue`s (`kueue.x-k8s.io/v1beta2`):**
   - `team-payments/team-payments-lq` pointing to `team-payments-cq`.
   - `team-risk/team-risk-lq` pointing to `team-risk-cq`.

## Acceptance Criteria

Run `make check LAB=share-the-gpus` to execute the black-box acceptance suite in `labs/share-the-gpus/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_GPUNodesAndKueueTopologyReady`: All 4 KWOK GPU nodes (`gpu-pool=h100`), `ResourceFlavor/h100-flavor`, both `ClusterQueue`s (`cohortName: ledger-gpu-cohort`), and both `LocalQueue`s exist and are active.
2. `Test02_QuotaAdmissionBorrowingAndPreemption`: `team-payments` consumes its 4 nominal GPUs, borrows `team-risk`'s 4 idle GPUs, queues a 3rd job (`suspend: true`) when the 8-GPU cohort is saturated, and has one job preempted when `team-risk` submits a `high-priority` 4-GPU job.
3. `Test03_CleanupReleasesCohortQuota`: Deleting test jobs cleanly returns both `ClusterQueue`s to `admittedWorkloads: 0`.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: `ResourceFlavor`, `ClusterQueue` Cohort, and `LocalQueue`s (60-90 min)
- Author `manifests/kueue-topology.yaml` using `kueue.x-k8s.io/v1beta2` (note `v1beta1` was removed in Kueue `v0.21.0`).
- Verify with `make check LAB=share-the-gpus TEST='Test01'`.

### Milestone 2: Cohort Borrowing, Queue Saturation, and Preemption (60-90 min)
- Configure `WorkloadPriorityClass` and `preemption` (`reclaimWithinCohort: Any`, `withinClusterQueue: LowerPriority`) and verify borrowing and reclamation under load.
- Verify the full suite with `make check LAB=share-the-gpus`.

## Break It

After all acceptance tests pass, inject these two scenarios against your cluster and record what you observe in `work/share-the-gpus/NOTES.md`:

1. **Observe borrowed quota live in `ClusterQueue` status:**
   Submit two 4-GPU suspended Jobs to `team-payments/team-payments-lq` (`low-priority`), then inspect `kubectl --kubeconfig .state/share-the-gpus/kubeconfig get clusterqueue team-payments-cq -o yaml` to see `status.flavorsReservation` reporting `borrowed: "4"` on `nvidia.com/gpu`. Delete both jobs afterward.
2. **Observe preemption in action:**
   While `team-payments` holds all 8 GPUs, submit a 4-GPU `high-priority` Job to `team-risk/team-risk-lq`, inspect `kubectl --kubeconfig .state/share-the-gpus/kubeconfig get workloads -A` to see the preempted `Workload` status condition (`Evicted` / `Preempted`), and verify `team-risk`'s job is admitted. Delete the jobs afterward.

## Explain It

Record concise written answers in `work/share-the-gpus/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why Kueue over `ResourceQuota`?** What two operational problems with GPU training jobs does Kueue solve that Kubernetes `ResourceQuota` cannot?
2. **Borrowing vs hoarding:** Why is cohort borrowing unsafe without `reclaimWithinCohort` preemption?
3. **Gang scheduling (`AllOrNothing`):** Why must a 4-pod distributed PyTorch job wait until all 4 pods fit instead of scheduling 2 pods immediately and starving other tenants?
4. **Checkpointing and preemption:** What must ML engineering teams build into `low-priority` training jobs before platform engineering enables GPU preemption?
5. **What breaks at 10x scale?** At 500 GPU nodes and 20 ML teams, how do you combine Kueue with Cluster Autoscaler `ProvisioningRequest`, multi-flavor fallback (H100 -> L40S), and OpenCost GPU showback?

### Predict, Try, Explain (`cnpa`, `cnpe`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations and official Kueue documentation links live in `labs/share-the-gpus/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Cohort borrowing (`cnpe/architecture-infra/multi-tenancy-resources`, `cnpe/architecture-infra/cost-rightsizing-scaling`):**
   - *Predict:* If `team-payments-cq` has `nominalQuota: 4` GPUs and `team-risk-cq` has `nominalQuota: 4` GPUs in `ledger-gpu-cohort`, what happens when `team-payments` submits three 4-GPU jobs while `team-risk` is idle?
   - *Try:* Execute Break It step 1 and inspect `kubectl --kubeconfig .state/share-the-gpus/kubeconfig get clusterqueue team-payments-cq -o jsonpath='{.status.admittedWorkloads} {.status.pendingWorkloads}'`.
   - *Explain:* Why do jobs 1 and 2 run while job 3 stays `suspend: true`?

2. **Preemption reclaiming borrowed GPUs (`cnpa/idps-devex/ai-ml-in-platform-automation`, `cnpa/measuring/platform-efficiency-productivity`):**
   - *Predict:* If `reclaimWithinCohort` were set to `Never` instead of `Any`, what would happen when `team-risk` submits a `high-priority` 4-GPU job while `team-payments` is borrowing all 4 of `team-risk`'s GPUs?
   - *Try:* Execute Break It step 2 and inspect the `Workload` events in `team-payments`.
   - *Explain:* How does `reclaimWithinCohort: Any` balance high GPU utilization with guaranteed team SLAs?
