# Lab 10 Notes: Fair-Share Multi-Tenant GPU Queues with Kueue (`share-the-gpus`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/share-the-gpus/README.md`.

## Context

- Why does Ledger use Kueue (`ClusterQueue`, `LocalQueue`, `cohortName`, preemption) instead of static Kubernetes `ResourceQuota` alone for shared GPU clusters?
- How do `ResourceFlavor` labels and tolerations steer workloads onto GPU pools cleanly?

## Decision

- How did you configure `h100-flavor`, `team-payments-cq`, `team-risk-cq`, `ledger-gpu-cohort`, `WorkloadPriorityClass` values, and preemption policies (`reclaimWithinCohort` + `withinClusterQueue`)?
- Why did you set `nominalQuota` to 4 GPUs per team inside an 8-GPU cohort?

## Options rejected

- What alternative designs did you consider (for example static per-namespace `ResourceQuota` with zero borrowing, disabling preemption so borrowed GPUs cannot be reclaimed, or letting jobs sit as unschedulable Pending pods in the default scheduler) and why did you reject them?

## Failure modes

- What happens when `team-payments` tries to submit 10 GPUs of work into an 8-GPU cohort?
- What happens when `team-payments` is borrowing `team-risk`'s 4 idle GPUs and `team-risk` submits a high-priority training job?
- What happens if a GPU job forgets to checkpoint before being preempted?

## What I would change at 10x scale

- How does Ledger extend Kueue across multiple GPU generations (H100 + L40S `ResourceFlavor` fallback), multi-node distributed training (`JobSet`/`PyTorchJob` gang scheduling with `AllOrNothing`), and cluster autoscaling (Karpenter/Cluster Autoscaler ProvisioningRequest)?
- How do you measure GPU utilization and queue wait times (Kueue Prometheus metrics + OpenCost showback in Lab 29)?
