# Interviewer Guide: A Low-Latency Order System That Must Not Lose an Order

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-traffic | aliases: scale, traffic, throughput, tps, ops, qps, orders, volume, burst, peak, how many
Baseline order volume is 15,000 orders/sec during trading/business hours (5,000 orders/sec average across 24 hours, ~430 million orders/day). Market-open and settlement-window bursts hit **80,000 orders/sec** for 2 to 5 minutes. Average order payload is ~512 bytes (serialized), and each order generates 3 to 5 state transitions (`ACCEPTED`, `RISK_CHECKED`, `RESERVED`, `EXECUTED`/`REJECTED`, `SETTLED`). Roughly 500,000 active accounts submit orders, with the top 50 institutional accounts generating 40% of total volume.

### topic: latency-and-slo | aliases: latency, slo, sla, p99, p999, speed, performance, tail latency, availability, uptime
Order intake acknowledgment (`POST /v1/orders` -> `202 Accepted` or `201 Created` with durable `order_id`) must achieve **p50 <= 5 ms, p99 <= 25 ms, and p99.9 <= 60 ms** inside the primary region (excluding client internet RTT). Availability SLO is **99.995%** during market hours (~2.2 minutes/month). Tail latency predictability matters more than squeezing p50 down to 100 microseconds.

### topic: durability-and-rpo | aliases: durability, rpo, rto, zero loss, data loss, fsync, wal, replication, quorum, crash, consistency
Hard regulatory requirement: **RPO = 0 for every acknowledged order**. Once the client receives HTTP `201`/`202` with an `order_id`, that order MUST survive a process crash, host power loss, NVMe disk failure, or full Availability Zone (AZ) outage without being lost. Automatic failover RTO across AZs must be <= 10 seconds. Unacknowledged orders (client timed out before receiving a response) may either commit or fail cleanly, and clients retry using a mandatory `idempotency_key`.

### topic: correctness-and-idempotency | aliases: correctness, idempotency, duplicate, double spend, balance, double execution, ordering, exact, linearizable
Every order must enforce three strict invariants:
1. **No duplicate execution:** Clients supply a UUID `idempotency_key` (retained for 24 hours). Retrying the same key returns the exact original `order_id` and state without reserving funds twice.
2. **No overdraft / double-spend:** Account balance and exposure checks must be strictly linearizable per `account_id` (two concurrent orders on the same account cannot both spend the same $10,000).
3. **Deterministic per-account sequencing:** State transitions for a single account/order must follow a strict monotonic sequence number so downstream `phoenix-ledger` sees an exact, auditable event order.

### topic: architecture-and-topology | aliases: regions, az, availability zones, multi-region, topology, network, rtt, consensus, raft
The primary order engine runs across **3 Availability Zones** in `us-east` (inter-AZ RTT is 0.8 to 1.5 ms, making synchronous Raft/quorum replication across 2 of 3 AZs feasible inside the 25 ms p99 budget). A warm DR standby exists in `us-west` (65 ms RTT away -- too far for synchronous cross-region writes on the 25 ms hot path, so cross-region replication is asynchronous with RPO <= 1 second for catastrophic full-region loss, documented explicitly in Ledger's disaster-recovery policy).

### topic: hot-accounts-and-sharding | aliases: sharding, partition, hot key, hot account, contention, locks, institutional, skew
The top 50 institutional accounts generate 40% of volume (~32,000 orders/sec during bursts; the single busiest institutional account can send **4,000 orders/sec**). Putting all accounts behind one global lock or one SQL database table fails immediately; sharding by `account_id` keeps per-account balance checks local to one shard, and single-threaded/actor-style per-shard state machines eliminate mutex/row-lock contention on hot accounts.

### topic: storage-and-retention | aliases: storage, wal, disk, nvme, snapshots, database, retention, audit, history, size
430 million orders/day x ~2 KB total event trail (order + 4 transitions) = ~860 GB/day raw (~250 GB/day compressed). Hot order state (active/open orders + last 24h idempotency keys + recent order lookups) is ~100 GB total and fits comfortably in RAM across shards. Completed orders stream asynchronously to a queryable SQL/OLAP store (90 days warm) and an immutable 7-year compliance archive in object storage.

### topic: downstream-integration | aliases: downstream, settlement, ledger, kafka, outbox, notifications, async, sync, risk
Balance reservation and basic risk-limit checks MUST happen synchronously before acknowledging the order (to reject overdrafts immediately). Downstream clearing, `phoenix-ledger` double-entry posting, analytics, and `phoenix-notify` customer webhooks happen asynchronously via a guaranteed **transactional outbox / replicated WAL event stream** so slow downstream services never stall order intake latency.

### topic: security-and-audit | aliases: security, auth, mtls, audit, compliance, tamper, signature, rbac
All external partner connections terminate mTLS at `wren-proxy` with per-account API keys and rate limits. Every committed order event carries a monotonic shard sequence number and cryptographic hash chain (or immutable append-only audit log) so regulators can verify zero gaps and zero tampering.

### topic: operations-and-team | aliases: team, operations, deploy, upgrade, gc, go, observability, metrics, failover
A 10-engineer core systems team builds and operates `phoenix-orders` (written in Go/Rust). Zero-downtime rolling upgrades must happen weekly via graceful leadership transfer (Raft `TransferLeader`) with <50 ms pause and zero dropped orders.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

At 09:30 EST market open, two things hit `phoenix-orders` at the exact same second:
1. **Full AZ failure mid-burst:** Availability Zone `us-east-1a` (hosting the Raft leaders for 40% of your shards, including the hottest institutional account sending 4,000 orders/sec) suffers an abrupt power/network blackout while total volume spikes to **80,000 orders/sec**.
2. **Client retry storm + downstream stall:** Seeing brief timeouts during the 3-second leader election, institutional trading bots immediately retry every in-flight order 5x (spiking ingress to **200,000 req/sec** with heavy duplicates), while the downstream settlement service stalls for 10 minutes.

Adapt your design for the remaining 25 minutes:
- Walk through the exact sequence during the `us-east-1a` blackout: how do you guarantee **zero lost acknowledged orders** (RPO = 0), fail over leaders in <= 10 seconds, and stay within p99 <= 25 ms once elections settle?
- How do you survive the **200,000 req/sec duplicate retry storm** (including 4,000+ req/sec on one hot account) without double-executing any order or blowing memory/latency?
- How do you keep order intake at p99 <= 25 ms while the downstream settlement service is completely stalled for 10 minutes?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes a standard stateless API + Postgres + Kafka setup with async replication or 2PC across services without clarifying RPO=0, p99 <= 25 ms, per-account linearizability, AZ vs region latency, or hot-account skew.
- **Acceptable:** Clarifies peak TPS (80k), latency SLO (p99 <= 25 ms), RPO=0 durability, idempotency keys, and 3-AZ deployment before drawing the architecture.
- **Senior:** Immediately nails the physics and invariants: 25 ms p99 allows **cross-AZ synchronous quorum (1-2 ms RTT)** but forbids synchronous cross-region writes (65 ms RTT); RPO=0 requires quorum `fsync` before HTTP 201/202; 4,000 TPS on one hot account demands lock-free/single-threaded per-shard state machines; and slow downstream services must be decoupled via an append-only WAL/outbox.

### Area 2: Numbers
- **Weak:** Ignores `fsync` latency, network RTT budgets, or per-shard throughput math.
- **Acceptable:** Calculates 80k orders/sec peak x 512 bytes = ~40 MB/sec payload (~860 GB/day total event log), sizes shard count (e.g., 64 to 128 shards -> ~600 to 1,250 orders/sec/shard average), and notes that 1-2 ms inter-AZ RTT fits inside 25 ms p99.
- **Senior:** Builds a complete **25 ms p99 latency budget** and proves the throughput math:
  - **Latency budget:** `wren-proxy` mTLS/auth/routing (~1-2 ms) + shard routing (~0.5 ms) + Raft quorum append + **group-committed `fsync`** across 2 of 3 AZs (inter-AZ RTT ~1.5 ms + NVMe `fsync` ~0.5-1.5 ms + group-commit batch window ~1-2 ms = **~4 to 6 ms**) + in-memory state machine apply (balance check + idempotency insert, <0.2 ms) + response (~1 ms) = **~7 to 10 ms p50, <20 ms p99**!
  - **Group commit math (critical!):** A single NVMe SSD can only do ~1,000-3,000 individual `fsync`s/sec, which would bottleneck a 4,000 TPS hot account! Batching (group commit every 0.5-1 ms or 32-64 entries) turns 4,000 TPS into ~500-1,000 `fsync`s/sec, easily saturating 4k-10k TPS per shard with <2 ms added latency.
  - **Idempotency memory math:** 430M orders/day x ~64 bytes (16B UUID + 8B order_id + status/overhead) = **~27 GB RAM globally** (~200-400 MB per shard across 64-128 shards) -> fits completely in RAM inside each shard's state machine!

### Area 3: Design
- **Weak:** Uses a multi-tenant SQL database with row-level locks (`SELECT ... FOR UPDATE`), synchronous HTTP calls to settlement/ledger, and async read-replicas.
- **Acceptable:** Shards by `account_id` across replicated consensus groups (Raft or synchronous replicated Postgres/CockroachDB/FoundationDB), checks idempotency keys + balance inside one atomic transaction, and publishes downstream events via transactional outbox + Kafka.
- **Senior:** Designs a clean, deterministic, Raft-replicated partitioned state machine (LMAX/TigerBeetle/etcd-style architecture):
  - **Edge (`wren-proxy`):** Terminates mTLS, validates auth, enforces per-account rate limits and retry-storm shedding, and routes by `hash(account_id)` directly to the current shard leader (cached routing table updated via watch/redirect).
  - **Partitioned Raft Shards (64 to 128 shards across 3 AZs):** Each shard is a 3-node Raft group (1 replica per AZ) with:
    - **Replicated WAL + Group-Commit `fsync`** on local NVMe SSDs (quorum = 2 of 3 AZs before committing).
    - **Single-Threaded Deterministic In-Memory State Machine** holding account balances, risk limits, open orders, and the 24-hour `idempotency_key -> order_id` map. Zero mutex contention, zero SQL lock waits, linearizable per account, handles 4,000+ TPS on a single hot account effortlessly.
    - **Periodic Snapshots** written asynchronously (copy-on-write / forked snapshot) so WAL truncation stays fast and crash recovery takes seconds.
  - **Decoupled Downstream Delivery:** Committed WAL entries are tailed asynchronously by stateless **Relay/Outbox workers** into Kafka -> `phoenix-ledger`, settlement, and `phoenix-notify`. Downstream stalls only grow the durable WAL/Kafka lag without adding 1 microsecond to order intake latency.

### Area 4: Failure and Recovery
- **Weak:** Claims async replication is "fast enough," ignores split-brain/stale leaders during AZ loss, or lets a 10-minute settlement outage block order acceptance.
- **Acceptable:** Explains Raft leader election on AZ failure (<10s), idempotency-key deduplication on client retries, and async Kafka buffering for the stalled settlement service.
- **Senior:** Traces all three minute-20 failure sequences with precision:
  - **`us-east-1a` blackout (RPO = 0):** Every previously acknowledged order was already `fsync`ed on a quorum (2 of 3 AZs), so at least one surviving replica in `1b` or `1c` holds every committed log entry. Raft elects a new leader among `1b`/`1c` within **1 to 3 seconds** (tuned election timeout ~500ms-1s, PreVote enabled to prevent disruptive elections). Because Raft's election restriction requires the new leader to hold all committed entries, **zero acknowledged orders are lost**, and any unacknowledged entry that never reached quorum is cleanly overwritten (clients retry safely with `idempotency_key`).
  - **200,000 req/sec duplicate retry storm:** Two layers absorb it: (1) `wren-proxy` enforces per-account concurrency/rate caps and coalesces or rejects duplicate in-flight `idempotency_key`s at the edge (optional short-lived edge dedupe cache for already-completed keys, returning the cached `201`/`order_id` without even hitting Raft!); (2) inside the shard leader, checking the in-memory `idempotency_key` map happens **before** proposing a new Raft entry, so duplicate retries of committed orders do NOT even touch disk/WAL!
  - **10-minute settlement stall:** Intake stays at <25 ms p99 because settlement consumes asynchronously from the replicated WAL/Kafka outbox. Monitor settlement lag and apply a **risk-exposure circuit breaker** only if unsettled exposure for an account breaches its risk cap (business-level risk control, not technical backpressure crashing intake).

### Area 5: Trade-Offs and Communication
- **Weak:** Claims RPO=0 across regions with 25 ms p99 (violating speed of light!), or avoids discussing GC pauses, disk `fsync` costs, or hot-account limits.
- **Acceptable:** Explains sync intra-region vs async cross-region replication, sync balance check vs async settlement, and SQL vs custom WAL/Raft trade-offs.
- **Senior:** Explicitly addresses the physics and engineering trade-offs: why 3-AZ sync Raft satisfies RPO=0 for AZ failures inside 25 ms while cross-region DR must be async (65 ms RTT); why group-commit `fsync` trades 1-2 ms of batching latency for 10x disk IOPS throughput; why single-threaded per-shard state machines beat general-purpose SQL locks on a 4,000 TPS hot account; and why Go GC tuning (`GOMEMLIMIT`, zero-allocation hot path, object pooling) or Rust matters for p99.9 <= 60 ms.

### What Separates a Senior Answer from an Acceptable One
- **Group-commit `fsync` math:** Acceptable answers say "call `fsync` on every write." Senior answers know raw NVMe `fsync` caps out around 1k-3k/sec and use **group commit** (batching concurrent proposals into one `fsync` every ~1 ms) to hit 4,000+ TPS on a single hot shard under 25 ms p99.
- **Read-before-propose idempotency dedupe:** Senior answers check the in-memory `idempotency_key` map on the shard leader (and optionally at `wren-proxy`) BEFORE proposing to Raft so a 200k req/sec duplicate retry storm does not write 200k/sec to WAL!
- **Speed-of-light honesty (AZ vs Region):** Senior answers immediately distinguish 3-AZ synchronous quorum (1.5 ms RTT, RPO=0) from cross-region DR (65 ms RTT, async RPO <= 1s) instead of hand-waving "synchronous multi-region under 25 ms."
- **Single-threaded deterministic shard state machine:** Senior answers eliminate SQL row-lock contention on the 4,000 TPS institutional account by serializing per-shard state transitions in memory on top of the replicated WAL.
- **Operational tail-latency hygiene:** Senior answers call out PreVote, Leader Leases (or ReadIndex), bounded snapshot IO throttling (so background snapshots do not spike NVMe `fsync` p99.9), and graceful `TransferLeader` for zero-downtime deploys.

### Five Hard Follow-Up Questions

1. **Change control:** You need to add a new risk-check rule and upgrade the `phoenix-orders` binary across all 128 shards without violating the 99.995% availability SLO or causing a 10-second leader election pause. How do you roll that out?
   - *Strong answer:* Ensure all WAL record formats and state-machine snapshots are strictly backward- and forward-compatible (versioned protobufs, expand-and-contract). Roll out **followers first** one AZ at a time (e.g., AZ-c followers -> AZ-b followers), verify replication lag and deterministic state checksums match leaders, then execute **graceful `TransferLeader`** from an old-version leader to an already-upgraded follower (takes <20 ms with zero election timeout!), upgrade the old leader, and verify canary shards before rolling out the remaining shards.

2. **Blast radius:** One institutional client submits a malformed burst or hits a bug that triggers a panic in the order state machine on Shard 7. If all 3 Raft replicas apply the exact same deterministic log entry, all 3 replicas of Shard 7 crash simultaneously ("poison pill in Raft"). How do you prevent that?
   - *Strong answer:* Validate and sanitize all inputs strictly at the API/leader boundary **before** proposing anything to Raft (schema, bounds, integer overflow, valid enum values). Keep the state-machine `Apply()` function pure, total, and panic-free (explicit error returns recorded as `REJECTED` events rather than panics), fuzz-test the state machine in CI, and isolate shards so a defect in Shard 7 never affects the other 127 shards.

3. **Rollback:** A newly rolled-out version of `phoenix-orders` has a subtle rounding bug in fee calculation that affects 0.5% of orders, discovered 15 minutes after promotion. You cannot discard the last 15 minutes of committed orders (RPO=0!). How do you roll back and fix the affected orders?
   - *Strong answer:* Never roll back by truncating the WAL or restoring a 15-minute-old snapshot (that would violate RPO=0!). Instead: (1) roll back the binary to the previous version using the same follower-first + `TransferLeader` procedure (safe because WAL schemas are backward-compatible); (2) emit **compensating adjustment events** into `phoenix-ledger` for the 0.5% of affected orders identified from the immutable WAL audit trail, preserving full double-entry auditability.

4. **Silent disk corruption and torn writes:** A host loses power mid-`fsync`, leaving a half-written (torn) WAL entry at the tail of the log on one NVMe drive, or a drive experiences silent bit-rot. How does your storage layer detect and recover from it?
   - *Strong answer:* Frame every WAL record with length + **CRC32C checksum** (and per-page/block checksums on snapshots). On startup, replay stops cleanly at a torn tail record (truncating only the uncommitted partial tail and syncing missing committed entries from Raft peers). If a CRC mismatch occurs inside an already-committed prefix (bit-rot), fail fast, quarantine the corrupted local disk, and rebuild that replica cleanly from a Raft snapshot streamed from the 2 healthy AZ replicas.

5. **Split-brain and stale leader reads:** During a brief asymmetric network partition, the old leader in `us-east-1a` is isolated from `1b` and `1c` (which elect a new leader), yet `wren-proxy` still routes a balance query or order request to the old leader for 1 second. How do you guarantee the old leader never serves stale state or double-spends?
   - *Strong answer:* For writes (orders), the isolated old leader can never commit to Raft because it cannot obtain a quorum of 2 of 3 replicas -- so it cannot reserve funds or acknowledge any order. For linearizable reads (balance checks or idempotency lookups), use Raft **ReadIndex** (confirming leadership with a quorum heartbeat) or strictly bounded **leader leases** tied to monotonic clocks with `check-quorum` enabled, so the old leader steps down automatically and rejects requests with `NOT_LEADER` (triggering `wren-proxy` to retry on the new leader).

### Prove It

Build and test the core crash-safe WAL/snapshot storage and edge proxy mechanics from this design in the matching `dayzero` labs:
- **Lab 17 (`labs/store-that-survives`):** Build `wren-kv`, a crash-safe Go key-value store with an `fsync` write-ahead log, CRC checksums, snapshots, and `SIGKILL` recovery tests (`make start LAB=store-that-survives`).
- **Lab 16 (`labs/edge-proxy`):** Build `wren-proxy` with rate limiting, timeouts, retries, and circuit breaking (`make start LAB=edge-proxy`).
<!-- /dayzero:scoring -->