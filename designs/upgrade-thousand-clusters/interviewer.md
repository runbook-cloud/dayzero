# Interviewer Guide: Upgrade 1,000 Kubernetes Clusters Safely

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: fleet-topology | aliases: scale, clusters, count, regions, size, nodes, topology, how many, distribution, multi-region
Ledger runs 1,050 production Kubernetes clusters across 6 regions in 3 geographic zones (Americas: `us-east`, `us-west`; Europe: `eu-west`, `eu-central`; Asia-Pacific: `ap-south`, `ap-northeast`), plus 20 non-production clusters (dev, staging, synthetic canary). Cluster sizes follow a heavy tail: roughly 700 small clusters (10 to 40 nodes), 300 medium clusters (40 to 150 nodes), and 50 large clusters (150 to 500 nodes hosting core `phoenix-checkout` and `phoenix-payments` traffic), totaling about 52,000 nodes. Clusters are self-managed on cloud VMs using immutable machine images and 3-node stacked-etcd control planes.

### topic: upgrade-scope | aliases: scope, what changes, versions, components, addons, cni, os, kernel, control plane, node
Three upgrade types run through the same system:
1. Kubernetes minor upgrades (control plane, node OS and kubelet, and core add-ons such as CNI, CoreDNS, ingress, and telemetry agents) three times per year. Minor versions cannot be skipped (N to N+1 only).
2. Monthly node OS and container runtime patch updates (kernel, containerd, kubelet patches).
3. Biweekly core add-on and `wren-*` platform daemonset updates.
Control planes upgrade in place one control plane node at a time. Worker nodes upgrade by immutable node-pool rolling replacement (surge new nodes, cordon, drain, terminate old nodes).

### topic: upgrade-timeline | aliases: timeline, deadline, cadence, duration, speed, how fast, completion, schedule, time
A normal Kubernetes minor upgrade must finish across all 1,050 production clusters within 14 calendar days (target 10 days to leave 4 days for fixing stuck clusters). Monthly OS patch rollouts must finish within 5 days. High-severity security patches must reach 100% of the fleet within 48 hours. Upgrading one cluster takes roughly 15 to 25 minutes for the control plane, plus worker replacement time of ~20 minutes (small), ~45 minutes (medium), or 2 to 4 hours (large 500-node clusters with stateful workloads).

### topic: maintenance-windows | aliases: freeze, change freeze, maintenance, business hours, peak traffic, blackout, calendar, holiday, timing
Roughly 180 core payment and checkout clusters (`phoenix-checkout`, `phoenix-payments`, `phoenix-ledger`) enforce regional peak-traffic blackout windows: no worker node drains between 09:00 and 21:00 local time Monday through Friday, and a full change freeze during the last 2 business days of each month for financial settlement. The remaining ~870 clusters may upgrade during local daytime if capacity headroom is healthy. Emergency security patches can override change freezes with Director-level approval, but must still respect service availability SLOs and PodDisruptionBudgets.

### topic: slo-and-availability | aliases: slo, sla, availability, uptime, error budget, downtime, latency, impact, traffic, failover
Core services (`phoenix-checkout`, `phoenix-payments`) carry a 99.99% monthly availability SLO (4.3 minutes of error budget per month) and a p99 latency target under 250 ms. Every critical service runs active-active across at least 2 clusters in each geographic zone and at least 2 zones globally, with traffic draining able to move requests off a single cluster within 60 seconds. Hard rule: never upgrade two clusters serving the same redundant service shard in the same geographic zone at the same time. Automation must pause if error-budget burn rate exceeds 2x for 5 minutes.

### topic: workloads-and-state | aliases: workloads, stateful, stateless, pdb, pods, drain, eviction, databases, batch, gpu
About 75% of workloads are stateless HTTP/gRPC services (`phoenix-api`, `phoenix-checkout`, `phoenix-notify`) with readiness probes and standard PodDisruptionBudgets (PDBs). About 15% are stateful workloads (Kafka, Redis, Cassandra, local-NVMe caches) that take 3 to 10 minutes per pod to resync and enforce `maxUnavailable: 1` PDBs. The final 10% are uncheckpointed `phoenix-worker` batch and ML jobs running 1 to 6 hours. Several legacy services also have misconfigured or zero-disruption (`minAvailable: 100%`) PDBs that stall a naive node drain indefinitely.

### topic: blast-radius-and-waves | aliases: blast radius, waves, rings, canary, concurrency, parallelism, cohorts, rollout, batch size
Ledger groups clusters into progressive rings:
- Ring 0: 20 dev, staging, and synthetic canary clusters (24-hour soak on minor upgrades).
- Ring 1: 1% of prod (~10 low-tier clusters across 3 regions, 12 to 24-hour soak).
- Ring 2: 5% of prod (~50 clusters, 12-hour soak).
- Ring 3: 20% of prod (~200 clusters).
- Ring 4: remaining ~75% (~790 clusters) in bounded waves.
During normal rollouts, at most 2% of cluster capacity in any region may upgrade concurrently, and never more than 1 cluster per redundant service pair. If more than 2% of clusters in a wave (or 2 clusters in Ring 1) fail health checks or burn error budget, the wave pauses automatically and blocks promotion to the next ring.

### topic: health-and-observability | aliases: health, monitoring, metrics, signals, observability, prometheus, wren-health, canary checks, telemetry
Each cluster runs Prometheus scraping control plane, etcd, kubelet, CoreDNS, node, and `phoenix-*` metrics, shipping aggregated metrics to regional long-term stores with 30 to 60 seconds of ingestion lag. The platform team already runs `wren-health` to check API server `/readyz`, etcd quorum and fsync latency, node readiness ratios, DNS resolution, and synthetic `phoenix-*` probes in under 5 seconds locally.

### topic: network-and-security | aliases: network, connectivity, vpc, firewall, pull, push, agent, credentials, private, rbac
Production clusters live in private VPCs with no public Kubernetes API endpoints. Clusters have outbound HTTPS connectivity to regional control endpoints, and private peering links regional hubs to a central management VPC, though cross-region management links occasionally experience 1 to 5 minute partitions. Security policy forbids storing long-lived cluster-admin kubeconfigs in a central database; upgrades must use short-lived OIDC/SPIFFE credentials (15-minute max TTL) or least-privilege in-cluster agents with scoped RBAC.

### topic: rollback-and-compatibility | aliases: rollback, downgrade, etcd, backup, snapshot, compatibility, revert, skew, deprecated api
Kubernetes control plane minor upgrades cannot be safely downgraded in place once etcd writes newer schema or API objects. Recovering a broken upgraded control plane requires either draining traffic to sibling clusters and rebuilding the cluster, or restoring a pre-upgrade etcd snapshot (which drops API mutations written since the snapshot). Worker node pools and add-ons can be rolled back quickly by reverting the node image launch template or GitOps release version. Kubernetes skew rules require upgrading the control plane before worker nodes; removed or deprecated APIs in tenant manifests have caused past upgrade outages.

### topic: compliance-and-team | aliases: compliance, audit, team, ownership, approvals, gitops, change control, operators, oncall, tooling
Ledger handles regulated financial transactions. Every production cluster mutation requires an immutable change record (approved release bundle digest, approver identity, timestamps, preflight and post-upgrade health evidence) retained for 7 years. The fleet platform team has 12 engineers (2 on-call at a time), so normal rollouts must run unattended and page humans only for paused waves or quarantined clusters. Existing tooling includes OpenTofu and Cluster API for infrastructure, plus Argo CD and Flux for add-ons and workloads.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Security just disclosed an actively exploited critical container-escape and `kube-apiserver` vulnerability (CVSS 9.8) affecting every cluster in the fleet. Regulators and executive leadership mandate patching **100% of internet-facing and payment clusters within 24 hours**, and the remaining clusters within **48 hours**.

Three conditions make this hard right now:
1. It is the **last business day of the month** (end-of-month financial settlement), normally a full change freeze under peak Americas and Europe load.
2. A network partition just severed connectivity between the central rollout coordinator and the **`eu-west` regional hub**, with no confirmed ETA for restoration.
3. Preflight scans report **25 clusters** with broken zero-disruption PDBs or 6-hour uncheckpointed `phoenix-worker` batch jobs that block worker node drains.

Adapt your design for the remaining 25 minutes:
- How do you compress the rollout from 14 days to 24 and 48 hours without violating the 99.99% payment SLO or triggering a fleet-wide outage?
- How does your system behave across the `eu-west` partition (safety against split-brain, local continuity vs fail-closed, and 7-year compliance auditability)?
- How do you handle the 25 blocked clusters without stalling the rest of the fleet or causing silent data loss?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Jumps straight into writing a bash loop or calling `kubectl`/Terraform against 1,050 clusters without asking about cluster size distribution, SLOs, change freezes, network topology, or what can and cannot be rolled back.
- **Acceptable:** Asks about fleet size, upgrade deadline, canary rings, and basic health checks, and notes that payment clusters have stricter availability needs.
- **Senior:** Systematically uncovers failure domains (redundant service pairs), change-freeze and compliance audit rules, workload types (stateless, stateful PDBs, long batch jobs), network/credential constraints (private VPCs, no static cluster-admin keys), and the asymmetry between control-plane and worker-node rollback before drawing boxes.

### Area 2: Numbers
- **Weak:** Gives hand-wavy estimates ("run 100 at a time") with no connection to per-cluster duration, regional capacity limits, or external bottlenecks.
- **Acceptable:** Computes basic cluster-hours (roughly 800 cluster-hours across 700 small, 300 medium, and 50 large clusters) and shows that ~20 concurrent upgrades finish within the 14-day window while respecting ring soak times.
- **Senior:** Connects numbers to real operational limits across both normal and emergency modes: calculates regional concurrency under the 2% cap (~3 to 4 clusters per region) and shows why 24-hour emergency patching requires raising concurrency (e.g., 5% to 10% while keeping pair-exclusion strict), estimates node churn (up to ~3,000 to 5,000 node replacements per hour in emergency mode), and identifies cloud VM API rate limits, container/OS image registry egress bandwidth, and etcd/Prometheus telemetry ingestion lag as concrete constraints.

### Area 3: Design
- **Weak:** Proposes a centralized imperative CI job or SSH/kubeconfig push runner holding static admin credentials for all 1,050 clusters, with flat scripts and no persistent per-cluster state machine.
- **Acceptable:** Designs a declarative control plane with an immutable release bundle (K8s version + OS image digest + add-on versions), ring/wave progression, preflight checks (deprecated API scan, etcd health, capacity headroom), and health-gated promotion integrated with `wren-health`.
- **Senior:** Designs a layered, level-triggered architecture:
  - **Immutable Release Bundle** signed and versioned (control plane + node image + add-on compatibility matrix) so every cluster converges to one tested tuple.
  - **Topology-Aware Wave Scheduler** that enforces failure-domain locks (never two clusters of the same `phoenix-*` pair concurrently), regional concurrency budgets, and blackout calendars.
  - **Regional Hubs + Pull Agents** (no static central cluster-admin keys; short-lived OIDC/SPIFFE identity) executing an idempotent per-cluster state machine (`Preflight -> EtcdSnapshot -> UpgradeCP -> VerifyCP -> RollAddons -> RollNodes -> Soak -> Done / Quarantined`).
  - **Independent Health Gate** combining fast local `wren-health` checks with regional SLO burn-rate queries so bad releases halt before the next wave starts.

### Area 4: Failure and Recovery
- **Weak:** Assumes "if anything fails, just roll back Kubernetes to the previous version" and ignores partial failures, stuck drains, or control-plane partitions.
- **Acceptable:** Mentions pausing the wave on failure, retrying transient cloud errors, taking etcd snapshots before control-plane upgrades, and handling stuck PDBs manually.
- **Senior:** Explicitly handles asymmetric rollback (worker/add-on rollback vs control-plane drain-away + rebuild or snapshot restore with data-loss trade-off), isolates stuck/bad clusters into a **quarantine lane** with automatic error-budget accounting so 25 stuck clusters never head-of-line block 1,025 healthy ones, designs **fail-closed lease fencing** across regional partitions so split-brain never upgrades both halves of a payment pair, protects against cloud API throttling with token-bucket budgets and backoff, and separates temporary drain pauses from permanent failures.

### Area 5: Trade-Offs and Communication
- **Weak:** Treats every requirement as absolute, oscillates when the 20-minute change arrives, or spends 30 minutes on minor YAML details while skipping failure modes.
- **Acceptable:** Explains at least two concrete trade-offs (for example, in-place vs blue-green cluster replacement, or push vs pull agents) and adapts reasonably to the 24-hour CVE requirement.
- **Senior:** Drives the conversation with clear structure and explicit priorities, states rejected alternatives with concrete reasons (for example, why blue-greening all 1,050 clusters is too costly/slow for routine patches yet remains the recovery path for broken control planes; why pull agents beat central push over flaky cross-region links), and pivots cleanly at minute 20 by explicitly negotiating risk (shortening soak time and overriding freeze windows while keeping Ring 0/1 verification, pair exclusion, and audit trails intact).

### What Separates a Senior Answer from an Acceptable One
- **Asymmetric rollback realism:** Acceptable answers say "roll back the cluster." Senior answers know Kubernetes control-plane minor downgrades are unsafe in place and design traffic shift + sibling redundancy + cluster rebuild (with etcd snapshot restore as a last resort) as the primary blast-radius defense.
- **Failure-domain awareness over flat percentages:** Acceptable answers cap concurrency at "5% of clusters." Senior answers lock on service-pair and geographic-zone failure domains so upgrading 2% of clusters never takes down both halves of `phoenix-payments`.
- **Quarantine lanes instead of global stalls:** Acceptable answers halt or block the pipeline when 25 clusters fail drains. Senior answers distinguish **release-caused systemic failures** (halt the entire fleet wave immediately) from **cluster-local defects** like broken tenant PDBs (quarantine those 25 clusters, notify owners, and keep patching the safe 1,025).
- **External dependency math:** Senior answers check cloud provider VM launch quotas, API rate limits, image registry fan-out, and KMS/CA signing rates before turning concurrency up 5x during a CVE emergency.
- **Operational empathy for a 12-person team:** Every automated pause produces a single actionable diagnosis and clear resume/skip/abort controls instead of 400 noisy pages.

### Five Hard Follow-Up Questions

1. **Change control:** During the 24-hour emergency CVE override, how do you enforce change control, artifact provenance, and the 7-year compliance audit trail without creating an informal SSH backdoor that bypasses policy?
   - *Strong answer:* Keep the exact same signed Release Bundle and policy pipeline, adding a dedicated **Emergency Fast-Track policy mode** that still requires cryptographic bundle signatures, automated Ring 0 smoke validation, and an explicit logged break-glass approval (Director identity + incident ticket ID) recorded immutably alongside every cluster's pre/post evidence. Never fall back to ad-hoc shell scripts.

2. **Blast radius:** Ring 0 and Ring 1 pass cleanly for 12 hours, yet Ring 3 hits a subtle CNI memory leak that only triggers under sustained production connection churn after 4 hours. How does your system bound blast radius, detect a slow-burn failure, and stop Ring 4 from starting?
   - *Strong answer:* Pair short-term synchronous health checks with **continuous background SLO and saturation monitors** (node memory slope, conntrack utilization, packet drop rate, `phoenix-*` error budget burn) across all recently upgraded clusters for 24 to 48 hours, not just during the upgrade step. Use a rolling-window gate that immediately trips a global fleet circuit breaker (freezing new cluster starts across all regions) whenever cross-cluster anomaly thresholds fire, and ensure Ring 1 includes at least one realistic high-churn shadow or production-representative workload.

3. **Rollback:** Fifteen production control planes finish upgrading to the new Kubernetes minor version, and 90 minutes later a bug in `kube-apiserver` causes `phoenix-payments` operators to stall. You cannot downgrade etcd safely in place. What is your exact rollback and recovery plan?
   - *Strong answer:* First, trip the global rollout halt so zero additional clusters start. Second, stop mutating workloads on the 15 affected clusters (pause GitOps auto-sync if needed to prevent thrashing) and shift `phoenix-payments` traffic to their un-upgraded sibling clusters using the 60-second traffic drain. Third, assess whether an upstream patch release fixes the bug forward (preferred when fast and safe); if not, provision fresh replacement clusters on the previous known-good bundle, migrate workloads cleanly, and retire the 15 affected clusters rather than risking corrupted etcd downgrades (reserving pre-upgrade etcd snapshot restore only for isolated cases where API state loss is verified safe).

4. **Partition and split-brain:** The central rollout coordinator loses network connectivity to `eu-west` mid-wave, and an operator fails the coordinator over to another region. How do you guarantee two coordinators never concurrently upgrade both clusters of a redundant `phoenix-payments` pair?
   - *Strong answer:* Separate **release intent** (signed Release Bundle replicated to regional hubs) from **pair-level execution leases**. For single-region service pairs, the regional hub owns the failure-domain lock (backed by strongly consistent regional consensus) and uses monotonic fencing tokens verified by the in-cluster agent before each step. For cross-region pairs, require a time-bounded lease from the global lock service; under partition, regional hubs **fail closed** for new cross-region pair mutations once their lease expires (finishing only in-flight safe node drains), while continuing locally scoped clusters only if an explicit pre-authorized emergency policy allows local execution with buffered tamper-evident audit logs synced upon reconnect.

5. **Scale bottlenecks and stuck clusters:** In 24-hour emergency mode, upgrading ~100 clusters concurrently replaces 3,000 to 5,000 nodes per hour. What breaks first outside Kubernetes, and how do you resolve the 25 clusters blocked on broken PDBs and 6-hour batch jobs?
   - *Strong answer:* Cloud provider VM creation APIs (instance launch and autoscaling group APIs), IP address exhaustion in VPC subnets (10% surge consumes extra pod/node IPs), container image registry pull limits, and TLS/OIDC token issuance hit limits first; mitigate with per-account/per-region token-bucket rate limiters, pre-baked node OS images with core system images cached, regional pull-through registry mirrors, and surge CIDR headroom checks in preflight. For the 25 blocked clusters: isolate them in the quarantine lane so they never block the rest of the fleet; patch control planes immediately (which does not require draining worker pods); for broken zero-disruption stateless PDBs, apply a policy-approved PDB override after verifying sibling-cluster traffic drain; for uncheckpointed 6-hour batch jobs, either cordon nodes immediately so no new jobs schedule while running jobs finish within the 48-hour budget, or coordinate explicit job kill/requeue with owners if the CVE requires immediate node termination.

### Prove It

Build and test the core mechanisms from this design in the matching `dayzero` labs:
- **Lab 1 (`labs/fleet-health`):** Build `wren-health` with bounded concurrency, per-cluster timeouts, Prometheus metrics, and leak-free fleet health checks (`make start LAB=fleet-health`).
- **Lab 6 (`labs/fleet-rollout`):** Build `wren-rollout`, a wave-based fleet rollout controller with health gates, automatic pause on failure, and rollback controls (`make start LAB=fleet-rollout`).
<!-- /dayzero:scoring -->
