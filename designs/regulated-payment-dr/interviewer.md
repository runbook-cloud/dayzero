# Interviewer Guide: Disaster Recovery for a Regulated Payment System

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: rpo-rto-and-compliance | aliases: rpo, rto, slo, sla, compliance, regulator, audit, loss, downtime, recovery, requirements
Financial regulators and Ledger's risk committee enforce strict disaster-recovery targets:
- **Single-AZ failure:** RPO = 0, RTO <= 60 seconds (fully automatic).
- **Full primary-region failure (`us-east` down):** **RPO <= 5 seconds** (target RPO = 0 for settled ledger commits where feasible, and strictly zero silent double-charges or unbalanced ledger entries), **RTO <= 15 minutes** (end-to-end from regional outage declaration to serving 100% of payment traffic in `us-west`).
- **Regulatory proof:** Must pass unannounced quarterly failover drills with automated audit evidence (exact timestamps, data-loss/reconciliation verification, and clean failback) retained for 7 years.

### topic: traffic-and-data-volume | aliases: scale, traffic, tps, volume, size, database, transactions, payments, throughput, how much
Peak payment volume is **4,000 payment transactions/sec** (1,200 TPS average, ~100 million transactions/day). Each payment writes ~1.5 KB across `phoenix-payments` and `phoenix-ledger` (double-entry journal rows + idempotency records + outbox events) = ~6 MB/sec peak write stream (~150 GB/day). Total hot relational database size is **18 TB** (2 years of active ledger + account balances), with 120 TB in immutable historical archive.

### topic: regions-and-latency | aliases: regions, multi-region, topology, latency, rtt, us-east, us-west, eu-west, active-active, active-passive
Primary US payment traffic runs in `us-east` (3 AZs, 1.5 ms inter-AZ RTT), with DR region `us-west` (3 AZs, ~65 ms RTT from `us-east`) and a separate optional third witness/arbiter region (`us-central`, ~35 ms RTT from both). Normal payment authorization p99 latency target is **<= 250 ms** (so a single 65 ms synchronous cross-region commit round-trip is tight but feasible for ledger commits if carefully budgeted, whereas multiple chatty cross-region queries are NOT).

### topic: failure-scenarios-and-threats | aliases: threats, failure modes, corruption, ransomware, regional outage, bad deploy, split brain, blast radius
DR must cover four distinct disaster classes:
1. Full primary-region cloud outage (`us-east` compute/network/storage unavailable).
2. Asymmetric network partition (`us-east` appears unreachable from `us-west`, yet `us-east` is still reachable by some customers/banks -- classic split-brain hazard!).
3. Logical data corruption or bad schema migration replicated immediately to DR replicas!
4. Ransomware or compromised admin credentials attempting to delete production databases and backups simultaneously.

### topic: dependencies-and-external-banks | aliases: dependencies, banks, card networks, stripe, visa, kafka, dns, auth, secrets, external
`phoenix-payments` connects to 4 external card networks and bank clearing gateways over dedicated leased lines / VPNs (present in BOTH `us-east` and `us-west`, though external partners require pre-warmed IP allowlists and active mTLS certs in `us-west`). Internal dependencies include KMS/HSM for PCI tokenization, OIDC identity provider, Kafka/event bus, and DNS/edge routing (`wren-proxy`). All control-plane dependencies must also survive a `us-east` loss (no hidden dependency on `us-east` IAM, container registry, or CI/CD to bring up `us-west`!).

### topic: database-and-replication | aliases: database, postgres, spanner, cockroachdb, replication, wal, backup, pitr, snapshots, storage
Current `phoenix-ledger` runs on PostgreSQL (synchronous replication across 3 AZs in `us-east`). Options for cross-region DR include: (a) Postgres synchronous or semi-sync WAL streaming to `us-west` (with continuous WAL archiving to immutable object storage every few seconds), or (b) distributed Raft/Paxos SQL (CockroachDB/Spanner-style) across `us-east`, `us-west`, and `us-central` with `us-east` leaseholders. Note: backups and WAL archives must also exist in an **isolated, immutable security account** (air-gapped/WORM) so compromised prod credentials cannot wipe them.

### topic: split-brain-and-fencing | aliases: split brain, fencing, stonith, quorum, witness, active, promote, dual write, double spend
In a regulated payment system, **split-brain (both `us-east` and `us-west` accepting writes simultaneously without coordination) is worse than 10 minutes of downtime**, because diverging ledger states can double-charge customers and take weeks of manual forensic accounting to unwind. Promotion of `us-west` must require explicit fencing (either consensus quorum via a 3rd witness region, or strict human + automated ingress/bank-egress cutoff before promotion).

### topic: cost-and-capacity | aliases: cost, budget, warm standby, pilot light, active-active, headroom, scaling, capacity
Running 100% idle 2x peak compute in `us-west` 24/7 is expensive, yet cold-starting 600 pods and warming 18 TB of database caches from scratch in 15 minutes is risky. Leadership approves a **warm-standby** budget (running 25% to 40% baseline compute in `us-west` continuously serving synthetic/read-only canary traffic, with pre-provisioned capacity reservations to scale to 100% within 5 minutes) OR active-active if justified by RPO=0 and cost-controlled.

### topic: testing-and-game-days | aliases: testing, game day, drill, chaos, verification, failback, runbook, automation
Regulators require quarterly live DR drills. Past teams avoided drills because failback was scary and manual. The DR design must treat **failback** (re-syncing `us-east` from `us-west` and switching back cleanly with zero lost transactions) as a first-class automated workflow, not an afterthought.

### topic: team-and-operations | aliases: team, operations, incident, oncall, decision, commander, approvals
A 12-engineer payments-reliability team operates the stack. Because full-region failover has irreversible side effects if triggered falsely on a brief WAN blip, **regional failover decision is human-approved ("one-button automated execution, human trigger")**, whereas single-AZ failover is 100% automatic.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Two disasters strike on different fronts:
1. **Ambiguous `us-east` brownout + partial partition:** `us-east` experiences a major cloud networking outage -- 60% of customer traffic and your `us-west` monitoring cannot reach `us-east`, **yet** 40% of `us-east` pods are still alive and still connected to two external bank gateways, actively processing ~1,200 TPS. The Incident Commander asks to fail over to `us-west` immediately to hit the 15-minute RTO.
2. **Logical corruption scenario:** Regulators also ask you to walk through how your DR design survives a **bad migration script** that accidentally zeroes out `available_balance` for 50,000 accounts in `us-east` -- which replicates cleanly to `us-west` in 50 milliseconds!

Adapt your design for the remaining 25 minutes:
- How do you execute the failover to `us-west` during the **partial `us-east` partition** within 15 minutes while **strictly guaranteeing zero split-brain** (not one duplicate charge or diverging ledger write from the 40% living `us-east` pods)?
- After `us-east` recovers 4 hours later, how do you **fail back** cleanly without losing the 4 hours of `us-west` transactions?
- How do you recover from the **replicated logical corruption** (zeroed balances) without losing valid payments that occurred after the bad migration?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes daily S3 backups and a manual Terraform apply in `us-west` without clarifying RPO (<=5s / 0), RTO (<=15m), split-brain hazards, logical corruption, external bank links, or hidden control-plane dependencies.
- **Acceptable:** Clarifies RPO/RTO, payment TPS, database size (18 TB), warm-standby vs active-active, and basic cross-region replication.
- **Senior:** Quickly identifies all four disaster classes (region outage, **partial partition / split-brain**, **replicated logical corruption**, and **ransomware/backup deletion**), uncovers hidden `us-east` control-plane dependencies (KMS/HSM, container registry, OIDC, DNS, bank VPNs), and treats failback and quarterly live drills as core design requirements.

### Area 2: Numbers
- **Weak:** Ignores replication bandwidth, 18 TB restore times, or the 65 ms cross-region RTT budget.
- **Acceptable:** Computes 4,000 TPS x 1.5 KB = ~6 MB/sec (~48 Mbps) WAL write stream (easily fits on cross-region links), notes 18 TB cannot be restored from cold snapshot inside 15 minutes (requiring continuous warm replication), and notes 65 ms RTT fits inside 250 ms p99 if kept to 1 round-trip.
- **Senior:** Connects numbers to real DR architecture decisions:
  - **Why warm-standby/continuous replica is mandatory:** Restoring 18 TB at 500 MB/sec takes **10 hours** (40x over the 15-minute RTO!). Only a continuously replicating hot/warm DB in `us-west` meets RTO <= 15m.
  - **Cross-region RPO=0 vs RPO<=5s math:** 65 ms RTT for 1 synchronous Raft/quorum commit (`us-east` + `us-west` + `us-central` witness) leaves ~185 ms inside the 250 ms p99 budget (feasible for single-statement ledger commits, impossible for 5-query chatty ORM transactions!). Alternatively, async streaming WAL with <1s lag meets RPO <= 5s with zero added p99 latency, requiring explicit reconciliation of the <=5s tail window on crash.
  - **15-minute RTO timeline budget:** Detection & human decision (3-5 min) + **fencing `us-east` ingress/egress/DB** (2 min) + DB promotion & validation (1-2 min) + `us-west` compute scale-up from 35% warm standby to 100% (3-4 min) + edge traffic shift (`wren-proxy` / Anycast, <30s) = **~10 to 13 minutes total**!

### Area 3: Design
- **Weak:** Async DB replica in `us-west` with a cold Kubernetes cluster, control-plane dependencies still in `us-east` (ECR/OIDC/Terraform state), and manual DNS failover.
- **Acceptable:** Designs a warm-standby `us-west` region with continuously replicating DB, pre-deployed `phoenix-*` pods at 30-40% capacity, mirrored container images/secrets/KMS keys, dual bank links, and automated failover scripts.
- **Senior:** Designs a **zero-hidden-dependency, split-brain-proof DR architecture**:
  - **Independent Regional Control Planes:** `us-west` has its own container image mirror, regional KMS/HSM keys, OIDC/identity replica, Terraform/GitOps state mirror, and live pre-tested bank VPN/mTLS links -- zero runtime dependency on `us-east`!
  - **Replication + Witness Fencing:** Either (a) 3-region consensus (CockroachDB/Spanner-style with `us-east` leaseholders, `us-west` replica, `us-central` witness -> RPO=0 and automatic quorum fencing!), OR (b) Postgres continuous WAL streaming to `us-west` + **external fencing / lease epoch** (edge `wren-proxy` cutoff + DB read-only fence + bank-egress fence) before promoting `us-west`.
  - **Immutable Air-Gapped Backups + Delayed Replica:** In addition to live replication, stream WAL + hourly snapshots into a **separate isolated AWS/GCP security account with WORM Object Lock** (ransomware-proof) AND maintain a **time-delayed replica** (e.g., 4-hour lag) or fast PITR capability specifically for logical corruption!
  - **Automated Failover & Failback Orchestrator:** Single versioned, idempotent failover/failback workflow exercised every quarter in live Game Days (even failing over real production traffic to `us-west` and running there for 24 hours).

### Area 4: Failure and Recovery
- **Weak:** Promotes `us-west` immediately while 40% of `us-east` is still writing to banks (causing catastrophic split-brain!), or assumes backups fix logical corruption without losing post-corruption transactions.
- **Acceptable:** Mentions cutting off `us-east` traffic before promoting `us-west`, re-syncing `us-east` on failback, and restoring from PITR backup for logical corruption.
- **Senior:** Traces all three minute-20 scenarios with rigor:
  - **Partial `us-east` partition (zero split-brain!):** NEVER promote `us-west` while `us-east` can still write! Execute strict **FENCE -> DRAIN -> PROMOTE -> SHIFT**: (1) Cut edge `wren-proxy` routing to `us-east` AND revoke/freeze `us-east` DB writer lease / bank-egress credentials (or revoke quorum via `us-central` witness so isolated `us-east` leaders step down automatically within seconds -- STONITH!); (2) verify `us-east` write rate == 0 (or quorum lease expired); (3) promote `us-west` with a strictly incremented **fencing epoch**; (4) scale `us-west` to 100% and shift global edge traffic; (5) run automated reconciliation against the 4 external bank gateways for the <=5s in-flight boundary window using deterministic `idempotency_key`s.
  - **Clean failback after 4 hours:** Never simply point traffic back to stale `us-east`! Re-initialize or `pg_rewind` / catch-up `us-east` as a **follower** of `us-west` until replication lag == 0; then perform a **planned zero-loss switchover** (brief 2-5s write pause / graceful leader transfer -> verify LSN/epoch match -> flip `us-east` to primary -> shift traffic).
  - **Replicated logical corruption (zeroed balances):** Live DR replicas are useless here because they faithfully replicated the bad `UPDATE` in 50 ms! Instead: (1) halt the buggy migration/job immediately; (2) spin up a **Point-in-Time Recovery (PITR)** clone from the immutable WAL archive (or the 4-hour delayed replica) to `T - 1 second` before the bad migration; (3) extract the exact pre-corruption balances for the 50,000 affected accounts, diff against valid ledger journal entries committed since `T`, and apply **auditable compensating double-entry journal transactions** on production -- recovering 100% of balances with ZERO loss of valid post-`T` payments!

### Area 5: Trade-Offs and Communication
- **Weak:** Confuses high availability (replication) with disaster recovery (corruption/ransomware protection), or skips failback completely.
- **Acceptable:** Explains warm-standby vs active-active cost, sync vs async replication latency, and human-triggered vs automated regional failover.
- **Senior:** Explicitly weighs key trade-offs: **human-approved regional failover** (prevents false-positive failover on a 30-second WAN flap, which is far more common than a real region death) vs **automatic AZ failover**; **RPO=0 3-region consensus** (+65 ms write latency, zero split-brain) vs **async warm-standby** (zero added latency, requires strict external fencing + 5s reconciliation); and why **live Game Days** (actually running prod in `us-west` quarterly) are the only way to catch hidden `us-east` dependencies like expired bank certs or unmirrored images.

### What Separates a Senior Answer from an Acceptable One
- **Fencing before promotion during a partial partition:** Acceptable answers say "fail over to `us-west`." Senior answers immediately spot the 40% living `us-east` split-brain trap and enforce **FENCE -> VERIFY QUIESCENCE -> PROMOTE** (via 3rd witness quorum or STONITH + bank/DB lease fence) before `us-west` accepts a single write.
- **Logical corruption != region outage:** Senior answers recognize that synchronous/async replicas replicate corruption instantly, and solve it with PITR / delayed replica + **compensating double-entry ledger repair** so valid post-corruption payments are not lost.
- **Hunting hidden primary-region dependencies:** Senior answers explicitly audit container registries, KMS/HSM keys, OIDC/IAM, CI/CD, DNS control planes, and external bank IP allowlists/VPNs so `us-west` can operate when `us-east` is completely gone.
- **Air-gapped WORM backup account:** Senior answers protect backups in an isolated security account with Object Lock so compromised prod credentials or ransomware cannot erase recovery points.
- **Failback and real Game Days as first-class design:** Senior answers design failback (`pg_rewind`/follower catch-up + planned switchover) from day one and prove RTO/RPO every quarter under real traffic.

### Five Hard Follow-Up Questions

1. **Change control:** How do you ensure a routine Terraform, Helm, or database schema change deployed to `us-east` does not silently drift or break `us-west`'s ability to take over in 15 minutes?
   - *Strong answer:* Drive both `us-east` and `us-west` from the exact same GitOps manifests and versioned infrastructure modules; run continuous **synthetic canary transactions** (read-only + test-merchant sandbox payments) in `us-west` every minute; verify bank VPN/mTLS handshakes continuously; and execute **quarterly live regional switchovers** (running real production traffic from `us-west` for 24 to 48 hours) so drift cannot hide for more than a quarter.

2. **Blast radius:** During a routine quarterly DR Game Day, an error in the failover script misroutes traffic or fails a precheck. How do you ensure a DR drill itself never causes a Sev-1 payment outage?
   - *Strong answer:* Run Game Days during off-peak low-risk windows with an explicit abort checklist and pre-flight health verification (confirming `us-west` replication lag <1s, 100% capacity scaled and warmed BEFORE switching, bank links verified). Shift traffic progressively (1% -> 10% -> 50% -> 100% via `wren-proxy` weights when doing a planned switchover, or instant revert to `us-east` if any SLO gate trips during pre-switchover phases).

3. **Rollback:** You declare a `us-east` outage and promote `us-west`, and 5 minutes after `us-west` starts serving live payments, `us-east` suddenly comes back online. Can you just "roll back" to `us-east`?
   - *Strong answer:* **Absolutely not!** Once `us-west` has accepted even 1 live payment, `us-east` is now stale/diverged. Keep `us-east` fenced out of ingress and bank gateways; stabilize production in `us-west`; then follow the formal **failback procedure** (re-attach `us-east` as a follower of `us-west`, verify zero replication lag, and run a planned switchover later during a calm window).

4. **Bank-gateway reconciliation for the <=5s RPO window:** Under async WAL replication, 3 seconds of committed `us-east` transactions (~3,600 payments) were sent to Visa/bank gateways right before `us-east` died and never reached `us-west`. How do you reconcile those 3,600 payments?
   - *Strong answer:* Every outbound bank authorization carries a deterministic Ledger `idempotency_key` (`payment_id`). Upon failover, an automated reconciliation job pulls the last 5 minutes of bank settlement/authorization status feeds (or queries pending transactions by timestamp/partner batch), compares against `us-west`'s `phoenix-ledger`, imports any settled transactions that missed replication, and voids/refunds any orphaned holds -- ensuring zero double-charges and exact ledger balance.

5. **Ransomware and credential compromise:** An attacker compromises a senior platform engineer's cloud admin credentials and tries to delete both the `us-east` and `us-west` databases AND all backups. How does your architecture stop total wipeout?
   - *Strong answer:* Store continuous WAL archives and daily snapshots in a **completely separate cloud security account/organization** using **S3 Object Lock (Compliance Mode WORM)** where even the root account cannot shorten retention or delete objects; require multi-party hardware-key approval (break-glass quorum of 2+ executives/security officers) for any destructive database/KMS-key deletion; and enforce mandatory 30-day KMS key deletion waiting periods.

### Prove It

Build and test the core control-plane recovery, multi-site failover, and Game Day mechanics from this design in the matching `dayzero` labs:
- **Lab 3 (`labs/cluster-from-scratch`):** Build a three-node HA control plane and perform real etcd snapshot backup and disaster recovery (`make start LAB=cluster-from-scratch`).
- **Lab 11 (`labs/two-sites-one-service`):** Route a service across two sites with BGP/FRR and test automated site failover (`make start LAB=two-sites-one-service`).
- **Lab 12 (`labs/game-day`):** Inject live faults with Chaos Mesh and execute incident remediation and postmortem verification (`make start LAB=game-day`).
<!-- /dayzero:scoring -->