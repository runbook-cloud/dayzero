# Interviewer Guide: A Shared GPU Platform for Training and Serving Models

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: fleet-and-hardware | aliases: scale, gpus, hardware, nodes, h100, a100, count, fleet, capacity, how many, nvlink, rdma
Ledger operates 1,024 GPUs across 128 bare-metal/VM nodes (8 GPUs per node, 80 GB HBM per GPU, intra-node NVLink, and 400 Gbps RoCE/InfiniBand inter-node RDMA fabric) split across 2 regions (`us-east`: 768 GPUs / 96 nodes; `eu-west`: 256 GPUs / 32 nodes). GPUs cost ~$30M in multi-year commitments, so leadership wants sustained fleet utilization above 75% (up from ~38% today) without violating inference SLOs.

### topic: workload-mix | aliases: workloads, training, inference, serving, batch, interactive, notebooks, mix, jobs, gang
Four workload classes share the fleet:
1. **Real-time inference** (`phoenix-fraud-ml`, `phoenix-risk-score`, `phoenix-assistant`): 30% of GPUs during off-peak, scaling up to 60% during business hours. Single-GPU or 2-GPU replicas; some small models fit 2 to 4 models per GPU via MIG/MPS.
2. **Distributed training jobs**: 8 to 256 GPUs (1 to 32 nodes), lasting 4 hours to 7 days. Require **all-or-nothing gang scheduling** (starting 15 of 16 nodes wastes GPUs and deadlocks NCCL).
3. **Batch inference & evaluation DAGs**: 1 to 16 GPUs, 15 minutes to 4 hours, interruptible.
4. **Interactive dev notebooks**: 1 GPU each, bursty, idle 60% of the time if not auto-reaped.

### topic: latency-and-slo | aliases: slo, sla, latency, availability, scale up, cold start, autoscale, startup, time
Real-time fraud/risk inference carries a 99.95% availability SLO and p99 latency <= 80 ms. When daytime traffic ramps up, inference services must scale out and serve traffic on reclaimed GPUs within **90 seconds** (including preempting lower-priority batch/training pods, pulling or mounting model weights, and loading into GPU HBM). Model weights range from 4 GB to 70 GB per model.

### topic: quotas-fairness-and-preemption | aliases: quota, fairness, sharing, borrowing, preemption, priority, cohorts, kueue, tenants, teams
12 ML teams belong to 3 business units (Fraud/Risk, Payments/Docs, Platform AI). Each team has a guaranteed nominal GPU quota (summing to 100% of the fleet) and belongs to a shared cohort so idle GPUs can be **borrowed** by other teams' training or batch jobs. When a team's inference scales up or a higher-priority job arrives, borrowed GPUs must be **preempted cleanly** (sending SIGTERM + grace window for emergency checkpointing before eviction) with fair-share ordering so one team cannot starve another.

### topic: hardware-failures-and-health | aliases: failures, xid, hardware, ecc, nccl, health, repair, node failure, reliability, mtbf
At 1,024 GPUs, hardware faults are routine: expect 2 to 5 GPU/NVLink/RDMA failures per week (NVIDIA XID errors, uncorrectable ECC memory errors, thermal throttling, dropped RDMA links). On a 32-node (256-GPU) training job, a single GPU failure crashes the entire NCCL communicator; without automated node health checks, taints, and checkpoint recovery, a single bad node can crash-loop a job for hours and burn tens of thousands of dollars.

### topic: storage-and-checkpoints | aliases: storage, checkpoints, weights, dataset, s3, lustre, nfs, cache, io, throughput
Training datasets (hundreds of TB) and model weights live in regional object storage (S3-compatible) backed by a high-throughput regional parallel filesystem / NVMe cache tier (capable of ~200 GB/sec aggregate read/write). A 256-GPU training checkpoint is ~500 GB to 1 TB; writing checkpoints synchronously to slow object storage stalls GPUs for minutes unless checkpoints are staged asynchronously to local NVMe / fast shared cache first.

### topic: networking-and-topology | aliases: network, topology, rdma, rack, leaf, spine, placement, locality, nccl
Inter-node all-reduce traffic is highly sensitive to network hops. The 96-node `us-east` cluster spans 6 racks (16 nodes / 128 GPUs per rack). Placing a 16-node training job inside a single rack (or across adjacent leaf switches) runs 25% to 40% faster than scattering pods randomly across all 6 racks, so topology-aware scheduling matters.

### topic: security-and-isolation | aliases: security, multi-tenancy, isolation, data, pci, pii, rbac, mig, gpu sharing, secrets
Fraud models train on sensitive financial transaction features (restricted by PCI/compliance). Training jobs and inference pods from different business units must not share the same GPU memory without hardware isolation (MIG) or dedicated node pools for regulated workloads; dataset buckets are accessed via scoped short-lived workload identity (OIDC/IAM) per namespace, never static keys.

### topic: scheduling-and-tooling | aliases: scheduler, kubernetes, kueue, volcano, ray, argo, kubeflow, operator, gitops
Ledger standardizes on Kubernetes with Kueue for queue/cohort/borrowing/preemption, Kubeflow Training Operator / Ray / Argo Workflows for distributed jobs and DAGs, and KEDA/HPA for inference autoscaling. Standard `kube-scheduler` alone cannot do gang scheduling, cohort borrowing, or topology-aware whole-job placement.

### topic: observability-and-team | aliases: observability, metrics, dcgm, monitoring, utilization, cost, team, chargeback, showback
An 8-engineer ML infrastructure team operates the platform. Teams need per-team GPU utilization, SM/tensor-core occupancy (not just "GPU allocated"!), memory bandwidth, RDMA throughput, queue wait times, preemption counts, and monthly cost showback/chargeback reports.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

A sudden wave of automated payment-fraud attacks hits `phoenix-checkout` in `us-east`, triggering two simultaneous stresses on the 768-GPU `us-east` cluster:
1. **Emergency inference scale-out:** `phoenix-fraud-ml` needs **160 additional GPUs within 90 seconds** to keep p99 fraud scoring under 80 ms, while 95% of the cluster is currently occupied by a 256-GPU (32-node) Risk training job (60 hours into a 72-hour run) and dozens of smaller 8-to-32-GPU training and batch jobs.
2. **Silent hardware straggler + checkpoint storm:** At the same time, one GPU node in the 256-GPU training job develops an uncorrectable NVLink/ECC error (causing NCCL timeouts), AND preempting 160 GPUs' worth of training jobs triggers **simultaneous emergency checkpoint writes** (~400 GB total) hitting shared storage at once.

Adapt your design for the remaining 25 minutes:
- How do you reclaim 160 GPUs and get `phoenix-fraud-ml` (with 20 GB model weights) serving traffic within **90 seconds** without killing the 60-hour 256-GPU training job if avoidable?
- How do you stop simultaneous emergency checkpoints from stalling storage and blowing the 90-second preemption budget?
- How do you automatically detect, cordon/drain, and replace the bad GPU node so the 256-GPU job recovers without burning hours in a crash loop?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes standard Kubernetes Deployments and Jobs with `nvidia.com/gpu: 1` without asking about gang scheduling, cohort borrowing, inference cold-start latency, hardware failure rates, topology awareness, or checkpoint storage.
- **Acceptable:** Clarifies fleet size (1,024 GPUs), training vs inference mix, 90-second inference scale-out, gang scheduling, and basic preemption.
- **Senior:** Systematically uncovers the hard constraints: 75%+ utilization target vs 90s inference scale-out (requiring fast weight loading + bounded preemption grace), all-or-nothing gang scheduling + rack topology locality, 2-5 GPU hardware faults/week, async local-NVMe checkpointing, and PCI/MIG isolation for regulated fraud workloads.

### Area 2: Numbers
- **Weak:** Ignores model weight load times, checkpoint write times, or preemption ordering math.
- **Acceptable:** Recognizes 160 GPUs = 20 nodes out of 96 in `us-east`, notes 20 GB model weights take time to pull over slow networks, and sees that 400 GB of simultaneous checkpoints can saturate shared storage.
- **Senior:** Does the exact 90-second critical-path budget math:
  - **90-second scale-out budget:** Preemption grace + pod termination (e.g., 20-30s) + container/runtime start (5-10s) + loading 20 GB model weights into GPU HBM (at 200 MB/s from S3 = 100s -> **FAILS!**; from local NVMe cache or regional 10+ GB/s parallel FS / peer-to-peer cache = **2 to 5 seconds!**) + model warmup/CUDA graph init (10-15s) = **~45 to 60 seconds total** (fits under 90s ONLY if weights are pre-staged/cached locally or on fast NVMe/RDMA storage!).
  - **Checkpoint storm math:** 400 GB / 20 nodes = 20 GB/node; writing locally to each node's NVMe SSD (at 3-5 GB/sec) finishes in **5 to 7 seconds** (avoiding shared-storage saturation) and flushes asynchronously to S3 in the background (or by a daemon) after the training pod exits!
  - **Blast-radius selection:** Reclaiming 160 GPUs from batch/eval jobs + idle notebooks + smaller/younger borrowing training jobs avoids killing the 60-hour 256-GPU run.

### Area 3: Design
- **Weak:** Relies on default `kube-scheduler` + manual team namespaces, pulls 20 GB model weights from S3 on every pod start, and lets training jobs write checkpoints synchronously to S3 on SIGTERM.
- **Acceptable:** Uses Kueue (ClusterQueues, Cohorts, PriorityClasses) for quota borrowing and preemption, Kubeflow/Ray for distributed training, node health daemon (DCGM/Node Problem Detector) for XID errors, and a shared high-speed filesystem for weights and checkpoints.
- **Senior:** Designs a cohesive, utilization-maximizing GPU platform:
  - **Scheduling & Fairness:** **Kueue** with per-team `ClusterQueue`s grouped into `Cohort`s (borrowing + lending), strict `PriorityClass` hierarchy (`Inference-Critical > Training-Guaranteed > Training-Borrowing > Batch/Eval > Interactive-Idle`), **gang scheduling** (all-or-nothing admission so partial jobs never deadlock), and **topology-aware placement** (pack multi-node jobs within a single rack/leaf switch; pack single-GPU inference onto fragmented nodes).
  - **Sub-90s Inference Scale-Out:** Keep a small **warm buffer / placeholder pool** (or pre-baked node images + local NVMe model-weight cache synced by a node DaemonSet for Tier-0 models like `phoenix-fraud-ml`), paired with fast container startup (lazy-pull/eStargz or pre-cached inference images) and MIG slicing for small models.
  - **Two-Tier Async Checkpointing:** Training jobs write periodic + SIGTERM emergency checkpoints to **local NVMe** (5-7s) while a background node-side uploader flushes completed checkpoints asynchronously to regional object storage.
  - **Automated Hardware Self-Healing:** Node health agent (NVIDIA DCGM + Node Problem Detector + active pre-job/post-job NCCL/GPU burn-in smoke tests) immediately taints unhealthy nodes (`gpu-unhealthy=xid:NoSchedule`), triggers automated remediation/replacement, and maintains a small **hot-spare node pool** (e.g., 2-3% of nodes = 2-3 nodes in `us-east`) so a 32-node job swaps in a healthy spare in minutes instead of waiting for cloud/hardware repair.

### Area 4: Failure and Recovery
- **Weak:** Preempts the 256-GPU job blindly (losing hours of work), lets pods wait 5 minutes for S3 checkpoints, and leaves the bad XID node schedulable so the training job crash-loops onto it again.
- **Acceptable:** Preempts lower-priority jobs first, uses periodic checkpoints for recovery, and cordons the bad GPU node on XID error.
- **Senior:** Solves all three minute-20 pressures cleanly:
  - **Smart Preemption Selection:** Kueue preempts in strict order: (1) idle interactive notebooks, (2) interruptible batch/eval jobs, (3) borrowing/lowest-priority/youngest small training jobs -- preserving the 60-hour guaranteed 256-GPU job unless no other GPUs exist.
  - **Bounded Grace + Local NVMe Checkpoint:** Enforce a hard **25-second `terminationGracePeriodSeconds`** for preemptible training pods; pods dump emergency checkpoint to local NVMe in ~5-10s and exit immediately, while the node-level background uploader ships it to S3 without blocking `phoenix-fraud-ml` from claiming the GPU.
  - **Auto-Healing the Straggler Node:** DCGM/health daemon detects the XID/ECC error within seconds, taints and cordons the bad node (preventing re-scheduling), notifies the training operator to restart the 32-node job onto a **hot-spare node** from the last checkpoint (losing minutes instead of hours), and runs automated GPU diagnostics/reset or hardware RMA on the quarantined node out-of-band.

### Area 5: Trade-Offs and Communication
- **Weak:** Treats all GPUs as interchangeable with no topology or isolation awareness, or keeps 50% of GPUs permanently idle "just in case."
- **Acceptable:** Explains static pools vs shared borrowing, MIG vs whole-GPU allocation, and checkpoint frequency vs training overhead.
- **Senior:** Explicitly weighs key trade-offs: warm-buffer size (5% idle headroom costs $1.5M/yr vs instant scale-out) vs aggressive preemption with local NVMe weight caching; checkpoint interval (every 15 min async NVMe = <1% overhead vs hourly S3 = huge lost work); rack-local gang placement (faster training, higher fragmentation) vs bin-packing; and why hardware MIG / dedicated node pools are mandatory for PCI-regulated fraud workloads rather than software MPS sharing.

### What Separates a Senior Answer from an Acceptable One
- **90-second critical-path math:** Acceptable answers say "preempt training and scale inference." Senior answers prove that pulling a 20 GB model from S3 takes >100s and **fails the 90s SLO**, designing pre-staged local NVMe / fast-tier weight caching + bounded 25s preemption grace.
- **Local NVMe async checkpointing:** Senior answers eliminate the minute-20 checkpoint storm by writing to node-local NVMe in <10s and uploading to S3 asynchronously after pod exit.
- **Hot-spare nodes + automated XID quarantine:** Senior answers know 1,024 GPUs suffer 2-5 hardware faults/week and prevent crash-looping 256-GPU jobs via DCGM tainting + pre-job health checks + a 2-3% hot-spare pool.
- **Gang scheduling + topology + preemption ordering:** Senior answers combine Kueue cohorts (reclaiming idle/batch/young-borrowing jobs first) with gang scheduling and rack-local placement.
- **Real GPU utilization metrics:** Senior answers measure SM/tensor-core occupancy and memory bandwidth via DCGM (exposing "allocated but 5% busy" zombies and idle notebooks) rather than just Kubernetes `requests` allocation.

### Five Hard Follow-Up Questions

1. **Change control:** You need to upgrade the NVIDIA GPU driver, CUDA runtime, and NCCL library across all 128 GPU nodes without breaking active 7-day training jobs or degrading `phoenix-fraud-ml` latency. How do you roll that out?
   - *Strong answer:* Package driver + container runtime + NCCL as an immutable node image. Validate on a 2-node canary pool with automated NCCL all-reduce bandwidth benchmarks and `phoenix-fraud-ml` p99 latency tests. Roll out by cordoning/draining nodes opportunistically between training job boundaries (and rolling inference nodes one replica at a time during off-peak hours), using a max-unavailable budget so fleet capacity never drops below inference + active guaranteed training needs.

2. **Blast radius:** A buggy training script from one team leaks GPU memory or submits 500 8-GPU jobs in a tight loop, trying to starve other teams or thrash Kueue preemption. How do you bound the blast radius?
   - *Strong answer:* Enforce per-team `ClusterQueue` nominal quotas, max borrowing caps, and max pending-job limits in Kueue; add **preemption dampening / minimum-run-time hysteresis** so a flapping job cannot endlessly evict neighbors; enforce container memory/GPU limits and auto-fail jobs that OOM-crash 3 times; and run PCI-regulated inference on dedicated or MIG-isolated pools.

3. **Rollback:** A newly deployed `phoenix-fraud-ml` v4 model has a memory-leak bug that OOMs GPUs after 10 minutes and causes p99 latency to spike to 400 ms. How do you detect it and roll back within 60 seconds without waiting for a fresh 20 GB weight download?
   - *Strong answer:* Because the local NVMe model cache retains the last N=2 immutable model versions (`v3` and `v4`), rolling back the inference Deployment to `v3` loads `v3` directly from local NVMe into GPU HBM in ~5 seconds! Canary progressive rollout (5% -> 25% -> 100%) with automated p99/error-rate gates halts `v4` before full fleet impact.

4. **GPU fragmentation:** Your cluster has 32 free GPUs scattered as 1 or 2 free GPUs across 20 different nodes, so a high-priority 16-GPU (2-node) training job is stuck pending even though 32 GPUs are idle. How do you prevent and resolve GPU fragmentation?
   - *Strong answer:* Use **bin-packing** (most-allocated scoring) for single-GPU inference and notebook pods onto dedicated "fragmentation-tolerant" nodes (keeping whole 8-GPU nodes contiguous for multi-node training), run periodic **descheduler / consolidation** sweeps during off-peak hours to migrate scattered 1-GPU inference replicas onto fewer nodes, and keep 8-GPU whole-node reservations for multi-node training cohorts.

5. **Zombie and low-efficiency jobs:** Dashboards show 95% of GPUs are "allocated," yet DCGM reports average tensor-core utilization is only 22% because teams leave interactive notebooks running overnight and run single-threaded data loaders that bottleneck GPUs. How do you fix this systematically?
   - *Strong answer:* Auto-reap idle interactive notebooks (e.g., <5% GPU utilization for 60 minutes -> snapshot workspace to storage and release GPU), surface per-team **effective GPU utilization** (DCGM SM/tensor occupancy vs allocated GPU-hours) in monthly chargeback reports, and alert owners when long-running training jobs sustain <30% GPU utilization for >30 minutes so data-loader bottlenecks are fixed instead of silently burning $30M hardware.

### Prove It

Build and test the core queueing, preemption, and workflow orchestration mechanics from this design in the matching `dayzero` labs:
- **Lab 10 (`labs/share-the-gpus`):** Configure fair-share multi-tenant queues, cohort borrowing, and preemption with Kueue (`make start LAB=share-the-gpus`).
- **Lab 21 (`labs/jobs-as-graphs`):** Build event-driven DAG pipelines with retries and artifact passing in Argo Workflows (`make start LAB=jobs-as-graphs`).
<!-- /dayzero:scoring -->