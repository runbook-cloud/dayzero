# Interviewer Guide: A Distributed Scheduler for Timed Jobs

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-traffic | aliases: scale, volume, jobs, qps, throughput, burst, spike, how many, traffic, schedules
Ledger has 500,000 active recurring cron schedules plus 2,000,000 one-off delayed jobs created per day, averaging roughly 1,200 job triggers per second across the day (~104 million executions per day). Traffic is heavily skewed toward round clock boundaries: 40% of recurring jobs fire on `:00`, `:15`, `:30`, or `:45`. Midnight UTC and top-of-the-hour peaks currently reach 35,000 job triggers inside a 10-second window (~3,500 triggers/sec sustained, with 1-second spikes up to ~12,000 triggers/sec). Ledger expects 3x growth over the next 2 years.

### topic: latency-and-slo | aliases: latency, slo, sla, accuracy, precision, delay, jitter, availability, uptime
Trigger latency SLO for Tier-0 and Tier-1 jobs is p95 <= 2 seconds and p99 <= 10 seconds from scheduled wall-clock fire time to worker pickup. Sub-second cron precision is not needed; 1-second schedule granularity is sufficient. Control-plane availability SLO is 99.95% for schedule CRUD APIs and 99.99% for dispatching already-registered Tier-0 jobs. Optional jitter (for example 0 to 60 seconds) is encouraged for Tier-2 bulk jobs, but forbidden on Tier-0 financial cutoff jobs.

### topic: delivery-and-semantics | aliases: semantics, delivery, duplicate, idempotency, exactly once, at least once, at most once, overlap, concurrency
Default delivery is at-least-once dispatch: every execution receives a deterministic `execution_id` (derived from `job_id` and `scheduled_fire_time`) plus a monotonic fencing token (`attempt` and `lease_epoch`) so `phoenix-*` receivers can deduplicate safely. Roughly 5% of legacy jobs (external bank wire files and partner webhooks) are not idempotent and request at-most-once behavior (prefer skipping and alerting a human over firing twice). Per-schedule overlap policies must support `ALLOW` (parallel runs), `FORBID` (skip new trigger while prior run is active), and `REPLACE` (cancel prior run and start the new one).

### topic: execution-model-and-runtime | aliases: execution, workers, runtime, duration, webhook, http, container, payload, size, timeout
`wren-jobs` dispatches jobs in two modes:
1. HTTP/gRPC callbacks (80% of jobs): workers send a signed request with a JSON payload (max 64 KB) to an internal `phoenix-*` service. Calls either finish synchronously in 50 ms to 30 seconds, or return `202 Accepted` and report progress via async heartbeat/completion callbacks.
2. Isolated batch task runs (20% of jobs): workers launch containerized jobs lasting from 1 minute up to 4 hours (such as ledger reconciliation or statement generation).
Long-running executions renew a lease heartbeat every 30 seconds so the scheduler can tell a slow healthy job from a crashed worker.

### topic: multi-tenancy-and-priority | aliases: tenancy, tenants, teams, priority, tiers, quotas, noisy neighbor, fairness, isolation
120 internal engineering teams share `wren-jobs` across three priority tiers:
- Tier 0 (Financial and settlement, ~5% of volume): `phoenix-payments` and `phoenix-ledger` cutoff jobs. Strict latency SLO, dedicated queues and worker capacity.
- Tier 1 (Product and operations, ~35% of volume): `phoenix-checkout`, `phoenix-notify`, and `wren-*` maintenance tasks.
- Tier 2 (Analytics and bulk, ~60% of volume): report exports, billing summaries, and cleanup sweeps. Best-effort during spikes.
In the past, one team accidentally scheduling 50,000 midnight jobs starved `phoenix-payments` settlement jobs by 20 minutes; strict per-tenant quotas and fair queuing are required.

### topic: retries-misfires-and-dlq | aliases: retry, retries, backoff, misfire, failure, poison pill, dlq, dead letter, timeout, catchup
Transient failures (HTTP 5xx, network timeout, worker crash) retry with exponential backoff plus jitter (default max 5 attempts, capped at 15 minutes). HTTP 4xx errors (except 408 and 429) fail permanently without retry. Exhausted jobs move to a Dead-Letter Queue (DLQ) with alerting and a replay API. When the scheduler or downstream is unavailable past a fire time, per-job misfire policies apply: `RUN_ONCE` (coalesce all missed runs into one immediate run), `SKIP` (drop missed runs older than a grace window), or `CATCH_UP_BOUNDED` (replay up to N missed runs, default max 5, to prevent catch-up storms).

### topic: regions-ha-and-rpo | aliases: region, multi-region, failover, ha, disaster recovery, rpo, rto, availability zones, split brain
`wren-jobs` deploys across 3 availability zones in `us-east` with a warm standby in `eu-west` (or regionally homed shards where each schedule has one active primary region). Targets are RPO <= 10 seconds for newly created schedules and execution state (zero lost state for committed Tier-0 executions) and RTO <= 2 minutes on full region loss. During failover or network partition, two regions must never dispatch the same schedule shard simultaneously.

### topic: timezones-and-clocks | aliases: timezone, dst, daylight saving, clock, ntp, skew, cron, calendar, schedule syntax
Teams need full IANA timezone support (`America/New_York`, `Europe/London`, `Asia/Singapore`) for business-day and local-midnight schedules, not UTC only. Daylight Saving Time transitions must behave deterministically: spring-forward skipped local times advance to the first valid instant (or skip per policy), and fall-back repeated local times fire once (first occurrence by default). Hosts synchronize clocks via chrony/NTP with 10 to 50 ms typical drift (occasionally spiking to 200 to 500 ms on loaded VMs), so fire-time decisions must be anchored per shard rather than relying on independent worker wall clocks.

### topic: storage-and-retention | aliases: storage, database, postgres, retention, history, logs, audit, query, state, size
Schedule definitions are small (~2 KB each, ~1 GB total for 500,000 schedules). Execution history is much larger: ~104 million runs/day at ~1 KB of metadata per execution equals roughly 100 GB/day raw (~700 GB for 7 days hot, ~9 TB for 90 days warm before compression). Teams need live status and 7 days of execution history queryable by `job_id`, `tenant`, and `status` in under 200 ms, 90 days warm searchable history, and a 7-year immutable cold audit archive in object storage for Tier-0 financial jobs.

### topic: security-and-auth | aliases: security, auth, authentication, authorization, rbac, signing, webhook, secrets, mtls, compliance
Internal teams authenticate via Ledger OIDC/SSO and scoped service tokens with namespace-level RBAC so Team A cannot modify, pause, or replay Team B's jobs. Every outbound HTTP/gRPC dispatch is signed (mTLS plus short-lived token or HMAC-SHA256 signature with timestamp and `execution_id`) to prevent spoofing and replay. Job payloads carry entity IDs only and must never store raw credentials; workers obtain runtime secrets on demand using short-lived workload identity.

### topic: operations-and-team | aliases: team, operations, deploy, upgrade, observability, metrics, alerting, cost, maintenance
A platform team of 6 engineers operates `wren-jobs`. Daily deployments of both scheduler and worker binaries must complete with zero missed Tier-0 runs (graceful draining of active leases and clean shard handoff). Required observability includes schedule-to-pickup lag (p50/p95/p99), overdue/misfired job counts, active lease count, retry and DLQ rates per tenant, shard load skew, and worker pool saturation.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Ledger just signed an enterprise payroll and billing partner and is launching a **Scheduled Transfers** feature on top of `wren-jobs`.

Two things happen at the same time on the 1st and 15th of the month at `00:00` in major regional timezones:
1. **10x Tier-0 burst:** **350,000 payment transfer jobs** fire within the same 60-second window (~5,800 triggers/sec sustained, with higher 1-second spikes). Every single one is **Tier 0**: double-executing a customer transfer is a Sev-1 regulatory incident, while delaying past 5 minutes misses bank clearing cutoffs.
2. **Ambiguous downstream hangs:** A partner banking gateway begins hanging for **25 seconds** before returning **HTTP 504** on 30% of transfer calls -- meaning the bank may or may not have already accepted the transfer.

Adapt your design for the remaining 25 minutes:
- How do you absorb a 350,000-job Tier-0 spike within 60 seconds without hot-shard database lock contention, starving other Tier-0 services, or missing the 5-minute cutoff?
- How do you handle the ambiguous 25-second timeout / HTTP 504 on money-moving transfers without double-charging customers OR silently dropping transfers?
- How do you stop 30% slow hanging calls from exhausting your worker fleet and taking down healthy tenants?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Jumps straight to a single Postgres table polled with `SELECT * FROM jobs WHERE next_run_at <= NOW()` without clarifying scale, burst shape, delivery semantics, multi-tenancy, long-running jobs, or timezone/DST rules.
- **Acceptable:** Asks about job volume, latency SLO, retries/DLQ, basic at-least-once semantics, and multi-region HA before proposing an architecture.
- **Senior:** Quickly pins down peak burst shape (top-of-hour skew vs average QPS), Tier-0 vs Tier-2 isolation, at-least-once vs at-most-once semantics, short HTTP callbacks vs 4-hour tasks, timezone/DST rules, misfire policies, and the storage split between 1 GB schedule definitions and 100 GB/day execution history.

### Area 2: Numbers
- **Weak:** Guesses shard counts or database capacity without calculating peak triggers/sec, daily execution rows, storage growth, or worker concurrency.
- **Acceptable:** Calculates baseline load (~1,200/sec avg, ~104M rows/day, ~100 GB/day raw history, ~3,500/sec normal top-of-hour burst) and sizes a sharded datastore and worker pool accordingly.
- **Senior:** Applies Little's Law and bottleneck math across both baseline and the 20-minute burst change:
  - Baseline: 500k schedules (~1 GB) vs ~100 GB/day execution logs (~700 GB/week hot, ~9 TB/90d warm raw).
  - 10x burst: 350k jobs/60s = ~5,800 triggers/sec sustained (plus 1s spikes); across 128 to 256 shards that is ~25 to 45 DB claims/sec per shard if hashed by `job_id` (not by `next_run_at`, which would melt one hot partition).
  - Hanging worker math (critical at minute 20): 5,800 req/s x 30% slow x 25 s = **~43,500 simultaneous blocked in-flight worker slots/connections** if timeouts and per-destination bulkheads are not enforced!

### Area 3: Design
- **Weak:** Single monolithic scheduler polling one unsharded database table and invoking target HTTP endpoints inline from the scheduler loop, with no leasing, fencing, or tenant isolation.
- **Acceptable:** Separates API service, sharded schedule datastore (indexed by `(shard_id, next_run_at)`), stateless/partitioned dispatcher nodes with leader/shard leases, durable message queue (Kafka or NATS JetStream), and worker pools with heartbeats and DLQ.
- **Senior:** Designs clean separation of concerns and avoids subtle distributed-systems traps:
  - **Sharding & Polling:** Hash schedules by `job_id` (or `tenant_id + job_id`) across logical shards (e.g., 128 to 512 virtual shards) with composite index `(shard_id, next_run_at)` so top-of-hour bursts fan evenly across all shards. Use a two-tier design (database as source of truth + pre-fetched in-memory timing wheel / short lookahead buffer, e.g., next 30 to 60 seconds, with atomic claim and `next_run_at` advancement).
  - **Schedule vs History Split:** Keep hot active schedules (~1 GB) and in-flight execution leases completely isolated from the 100 GB/day append-only execution log (time-partitioned tables or event stream -> cold object storage archive).
  - **Tiered Fair Queuing & Bulkheads:** Separate queues and worker pools for Tier 0, Tier 1, and Tier 2, plus per-tenant token buckets and per-destination concurrency caps (bulkheads) so a slow banking gateway never starves healthy services.
  - **Timezones & DST:** Store `timezone` + cron expression alongside computed UTC `next_run_at`, recompute on every fire (and via background migration when IANA `tzdata` updates), and enforce deterministic DST skip/dedupe rules.

### Area 4: Failure and Recovery
- **Weak:** Claims "use distributed locks so jobs run exactly once" and ignores GC pauses, ambiguous HTTP 504 timeouts, poison pills, or post-outage catch-up storms.
- **Acceptable:** Handles worker crashes via lease expiry and retries with backoff, mentions DLQ for poison pills, and uses `execution_id` for idempotency on retries.
- **Senior:** Confronts every hard failure mode directly:
  - **Monotonic Fencing Tokens:** Every shard lease carries a strictly increasing `epoch` checked on every DB write/claim so a paused or partitioned former shard owner cannot double-dispatch after wakeup.
  - **Ambiguous 504 / Money Movement:** Recognizes that a scheduler cannot guarantee "exactly-once effect" alone across an unreliable network; transitions ambiguous Tier-0 transfer timeouts into a **PENDING_RECONCILIATION** state rather than blind retry, querying the ledger/bank status API with the deterministic `execution_id` (idempotency key) before deciding to mark succeeded, retry safely, or escalate.
  - **Worker Exhaustion & Poison Pills:** Enforces per-destination circuit breakers, tight connect/read timeouts, per-target concurrency bulkheads, and separate retry queues so slow 25s calls never block fast callbacks.
  - **Misfire Storm Protection:** Applies per-job misfire policies (`RUN_ONCE`, `SKIP`, `CATCH_UP_BOUNDED`) plus global dispatch rate ceilings after an outage so recovery does not DDoS downstream `phoenix-*` services.

### Area 5: Trade-Offs and Communication
- **Weak:** Gives vague textbook buzzwords without tying choices to Ledger's constraints, or breaks down when the 10x burst + 504 ambiguity arrives at minute 20.
- **Acceptable:** Articulates concrete trade-offs (DB polling vs timing wheel, push vs pull workers, at-least-once vs at-most-once) and adjusts the design meaningfully after minute 20.
- **Senior:** Explicitly weighs rejected options with clear reasoning (for example, why sharding by `next_run_at` fails at midnight; why storing execution logs in the same table as active schedules causes vacuum/index bloat; why synchronous retries on ambiguous bank 504s are worse than an explicit reconciliation state), keeps tight time control, and clearly separates what `wren-jobs` guarantees from what downstream `phoenix-payments` must implement.

### What Separates a Senior Answer from an Acceptable One
- **End-to-end truth about "exactly once":** Acceptable answers say "put a unique key in the DB so we get exactly-once execution." Senior answers explain why a network timeout after the bank accepts a transfer creates an ambiguous state that the scheduler alone cannot solve -- requiring an explicit `RECONCILING` state + status-inquiry protocol + end-to-end idempotency key on the payment ledger.
- **Little's Law under slow failures:** Senior answers immediately calculate that 30% of 5,800 req/s hanging for 25 seconds locks up ~43,500 concurrent worker slots, proving why per-destination bulkheads, async callbacks, and circuit breakers are mandatory rather than optional polish.
- **Sharding key choice:** Acceptable answers partition by timestamp or leave a single DB queue. Senior answers hash by `job_id` and index `(shard_id, next_run_at)` specifically to defeat the `00:00` thundering herd.
- **Data lifecycle separation:** Senior answers refuse to mix 1 GB of mutable active schedules with 100 GB/day of append-only execution logs so table bloat never degrades scheduling lag.
- **Fencing across partitions and failovers:** Senior answers trace the full GC-pause / split-brain sequence and prove how monotonic shard epochs reject stale dispatches.

### Five Hard Follow-Up Questions

1. **Change control:** You need to deploy an update to the cron parser, DST next-run calculator, or IANA `tzdata` bundle affecting 500,000 active schedules. How do you test, stage, and roll out that change without silently shifting hundreds of financial cutoff times by an hour?
   - *Strong answer:* Run an offline **shadow diff** computing `next_run_at` across all 500,000 production schedules with old vs new parser/`tzdata`, flagging every schedule whose fire time changes and categorizing expected DST updates vs unexpected diffs. Require explicit review for Tier-0 diffs, roll out the new scheduler binary by canary shard (starting with internal/Tier-2 shards), compare shadow vs live fire times via metrics before promoting to Tier-0 shards, and store a `calc_version` alongside `next_run_at` for auditable recomputation.

2. **Blast radius:** One team deploys a buggy script that registers 100,000 Tier-1 jobs for `00:00:00 UTC`, or one downstream service degrades from 50 ms to 25 s latency. How does your system isolate the blast radius so Tier-0 settlement jobs and the other 119 teams stay within SLO?
   - *Strong answer:* Enforce admission quotas at the API layer (max active schedules per tenant, max schedules per 1-minute bucket per tenant, automatic jitter injection for non-Tier-0 bulk schedules). In dispatch, isolate Tier 0 onto dedicated queues and worker pools, use hierarchical fair queuing / per-tenant token buckets on shared tiers, and enforce **per-destination concurrency bulkheads + adaptive circuit breakers** on workers so a hanging downstream caps out at its own small concurrency budget instead of consuming the shared worker pool.

3. **Rollback:** A new scheduler release rolls out and, because of a lease-expiry bug, begins marking healthy in-flight leases expired early and double-dispatching jobs. How do you detect it within seconds, stop the damage, and roll back cleanly without dropping queued work or causing a catch-up storm?
   - *Strong answer:* Alert immediately on sudden spikes in duplicate `execution_id` attempts (`attempt > 1` rate), premature lease-reclaim counts, and `at-most-once` conflict counters. Trigger an automated or one-command **dispatch pause / circuit breaker** for affected shards (or freeze lease-reclaim sweep while keeping active workers finishing), roll back the stateless scheduler deployment to the previous immutable release while preserving the durable execution/schedule tables (schema changes must be strictly backward-compatible expand-and-contract), and resume with bounded catch-up rate limits and misfire coalescing so recovery does not flood targets.

4. **Split-brain and fencing:** Scheduler Node A owns Shard 17, freezes in a 40-second GC pause or network partition, and the coordinator reassigns Shard 17 to Node B. Node A unfreezes mid-batch and tries to dispatch 200 jobs. Walk through the exact mechanism that prevents duplicate execution.
   - *Strong answer:* Shard ownership uses a lease in a strongly consistent store (e.g., Raft/etcd/Postgres) that increments a monotonic `shard_epoch` on every acquisition. Every claim transaction in the schedule/execution store includes `WHERE shard_epoch = $my_epoch` (and creates the `execution` row with a `UNIQUE(job_id, scheduled_fire_time)` constraint). When Node A wakes up with stale epoch `E` after Node B took `E+1`, Node A's DB claim fails atomically -- and even if Node A had already queued a message before pausing, the worker/dispatcher checks the execution's `lease_epoch` (and downstream verifies `execution_id`) before invoking the target.

5. **Storage growth and catch-up storms:** Execution history grows by ~100 GB/day (~104M rows/day), and after a 15-minute regional database failover, 1.1 million jobs are overdue. How do you keep polling queries under 10 ms a year from now and prevent recovery from DDoSing `phoenix-*` services?
   - *Strong answer:* Keep active schedules (~1 GB) in a lean, regularly vacuumed table indexed on `(shard_id, next_run_at)` with `state = ACTIVE` partial indexing; emit execution lifecycle events asynchronously to Kafka/stream storage -> daily time-partitioned hot tables (drop whole partitions after 7 days with zero expensive `DELETE` scans) -> compressed Parquet in object storage for 90-day warm query and 7-year Tier-0 audit archive. After the 15-minute outage, apply each job's misfire policy (`RUN_ONCE` coalescing or `SKIP` past grace window) BEFORE enqueueing, prioritize Tier 0 over Tier 1 and Tier 2, and drain overdue backlog through a configurable per-tier and per-destination token-bucket rate limiter so recovery never overwhelms `phoenix-*`.

### Prove It

Build and test the core execution mechanics from this design in the matching `dayzero` lab:
- **Lab 15 (`labs/job-runner`):** Build `wren-jobs`, a concurrent Go job runner with worker leases, bounded concurrency, exponential backoff retries, poison-pill dead-lettering, and crash recovery (`make start LAB=job-runner`).
<!-- /dayzero:scoring -->
