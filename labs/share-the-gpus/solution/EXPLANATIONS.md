# Reference Explanations: Kueue Quotas, Cohort Borrowing, and Preemption

This file answers the **Predict, try, explain** prompts from `labs/share-the-gpus/README.md`.

## 1. Static `ResourceQuota` vs Kueue Job-Level Queueing and Borrowing (`cnpe/architecture-infra/multi-tenancy-resources`, `cnpe/architecture-infra/cost-rightsizing-scaling`)

### Why Kueue avoids idle GPUs and half-scheduled deadlocks
- Standard Kubernetes `ResourceQuota` enforces a hard ceiling per namespace: if `team-risk` has 4 idle GPUs, `team-payments` cannot borrow them, leaving expensive accelerators idle. Worse, `ResourceQuota` operates at pod creation time, so multi-pod training jobs can get half-scheduled and deadlock holding partial GPUs.
- Kueue (`kueue.x-k8s.io/v1beta2`) holds Jobs in `suspend: true` state until the entire workload's resource request fits into a `ClusterQueue` (all-or-nothing admission).
- By placing `team-payments-cq` and `team-risk-cq` in the same `cohortName: ledger-gpu-cohort`, `team-payments` can seamlessly borrow `team-risk`'s 4 idle GPUs (running 8 GPUs total), while a 3rd job exceeding the 8-GPU cohort stays cleanly suspended in the queue instead of spamming unschedulable Pending pods.

### Official documentation
- Kueue Concepts (`ResourceFlavor`, `ClusterQueue`, `LocalQueue`, Cohorts): https://kueue.sigs.k8s.io/docs/concepts/
- Kueue Preemption (`reclaimWithinCohort` and `withinClusterQueue`): https://kueue.sigs.k8s.io/docs/concepts/preemption/

## 2. Reclaiming Borrowed GPUs via Preemption (`cnpa/idps-devex/ai-ml-in-platform-automation`, `cnpa/measuring/platform-efficiency-productivity`)

### How `reclaimWithinCohort: Any` protects guaranteed nominal quota
- Without preemption, borrowing turns into hoarding: if `team-payments` borrows `team-risk`'s 4 GPUs for a 12-hour batch run, `team-risk` would be locked out of its own guaranteed `nominalQuota: 4`.
- Setting `reclaimWithinCohort: Any` lets `team-risk-cq` immediately evict (re-suspend) `team-payments`'s borrowing workload whenever `team-risk` submits a job needing its own nominal quota, guaranteeing both high cluster utilization AND strict SLA isolation for each team's reserved capacity.

### Official documentation
- Kueue Cohort Borrowing and Fair Sharing: https://kueue.sigs.k8s.io/docs/concepts/cluster_queue/#cohort
