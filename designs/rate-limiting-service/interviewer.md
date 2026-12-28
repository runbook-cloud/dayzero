# Interviewer Guide: A Rate-Limiting Service

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-traffic | aliases: scale, traffic, rps, qps, volume, checks, throughput, keys, tenants, how many
Ledger processes 400,000 API requests/sec globally at peak (120,000 RPS average) across 3 regions (`us-east`: 50%, `eu-west`: 30%, `ap-south`: 20%). Each request evaluates 2 to 3 rate-limit dimensions (for example, global route limit + per-merchant API key limit + per-IP limit), producing up to **1 million limit checks/sec globally** (~500,000 checks/sec in `us-east`). There are 50,000 active merchant API keys, 2 million active IP/user buckets per minute, and 500 configured rate-limit rules.

### topic: latency-and-slo | aliases: latency, slo, sla, overhead, p99, speed, performance, availability, uptime
Rate-limit decision overhead on the hot request path must stay **p50 <= 1 ms and p99 <= 3 ms** inside each region. Availability SLO is **99.99%**. The rate limiter must NEVER become a hard global outage trigger for `phoenix-payments`: default failure mode for normal APIs is **fail-open** (with a local per-proxy safety cap), while security-sensitive endpoints (`/v1/login`, `/v1/card-verify`) explicitly require **fail-closed** (or strict local fallback cap).

### topic: algorithms-and-accuracy | aliases: algorithm, token bucket, leaky bucket, sliding window, fixed window, accuracy, overshoot, burst, precision
Two accuracy classes exist:
1. **Standard API traffic (95% of checks):** Token bucket or sliding-window counter supporting short bursts (e.g., 2x sustained rate for 5 seconds). Small bounded overshoot (up to 5% across nodes or regions) is acceptable in exchange for <3 ms latency.
2. **Strict quota / anti-abuse endpoints (5%, e.g., SMS OTP `/v1/notify/otp`, card-bin checks, free-tier daily quotas):** Must keep overshoot under 1% within a region and prevent fixed-window boundary doubling (e.g., sending 2x quota across `:59` and `:01`).

### topic: multi-region-and-global-limits | aliases: regions, multi-region, global, wan, cross-region, sync, gossip, local, distribution
Clients can hit any of the 3 regions (`us-east`, `eu-west`, `ap-south`, 70 to 160 ms RTT apart). Calling a single central Redis in `us-east` from `ap-south` would blow the 3 ms latency budget immediately. Most limits are regional or eventually-consistent global limits (converging within 1 to 2 seconds across regions), with a small set of global daily quotas.

### topic: hot-keys-and-skew | aliases: hot key, skew, partition, shard, celebrity, redis, contention, merchant, noisy neighbor
Traffic is heavily skewed: the top 20 enterprise merchants generate 45% of all API traffic, and a single global route key like `route:/v1/checkout` receives **150,000 checks/sec** in `us-east`. A naive single-key Redis `INCR` on `route:/v1/checkout` will bottleneck one Redis CPU core and spike p99 latency for every key on that shard.

### topic: rule-management-and-updates | aliases: rules, config, updates, propagation, control plane, dynamic, headers, response
Product and security teams update rate-limit rules ~20 times per week (plus urgent emergency rules during attacks). Rule updates must validate against schema/bounds and propagate to all `wren-proxy` and rate-limiter nodes within **10 seconds** without restarting proxies. Rejected requests must return HTTP `429 Too Many Requests` with accurate `Retry-After` and `X-RateLimit-Remaining` headers.

### topic: client-and-integration | aliases: integration, envoy, proxy, wren-proxy, sidecar, grpc, library, architecture, placement
Traffic enters through `wren-proxy` / Envoy gateways (roughly 300 proxy pods in `us-east`, 180 in `eu-west`, 120 in `ap-south`). Rate-limiting logic can run as an embedded local cache/library inside `wren-proxy`, a regional gRPC rate-limit service (Envoy `ratelimit` protocol), or a hybrid of both.

### topic: memory-and-storage | aliases: memory, storage, redis, ttl, state, size, eviction
Active rate-limit state is ephemeral and small: 2 million active keys x ~128 bytes (key + counter + timestamp + Redis/in-memory overhead) is roughly **256 MB per region** (under 1 GB even with 3x safety headroom and replication). Long-term persistence is not required for short-window counters (1s to 1h), though daily quotas should survive a single Redis node restart via replication.

### topic: security-and-abuse | aliases: security, ddos, bypass, spoof, x-forwarded-for, api key, shadow, dry run
Attackers frequently spoof `X-Forwarded-For` headers or rotate IPs to evade limits; the proxy must derive client IP from the trusted edge peer/hop count and key authenticated limits on verified JWT/API-key subject IDs. Teams need a **shadow (dry-run) mode** to test new stricter limits in production without dropping traffic before enforcing them.

### topic: observability-and-team | aliases: observability, metrics, monitoring, cardinality, alerting, team, operations
A 6-engineer edge/platform team operates the rate-limiting service. Emitting Prometheus metrics with raw `api_key` or `client_ip` labels would explode metric cardinality; observability must aggregate by `rule_id`, `tier`, and `decision` (`allow`, `deny`, `fail_open`, `shadow_deny`), while sampling top denied keys into structured logs/events for debugging.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Two events hit `us-east` during peak traffic:
1. **Hot-key + Redis shard outage:** A buggy partner SDK enters a tight retry loop hammering `/v1/checkout` at **300,000 req/sec** using a single enterprise API key (`key_ent_01`), AND at the exact same moment the Redis primary shard holding `key_ent_01` and `route:/v1/checkout` fails over (12-second outage + reconnection storm).
2. **Global SMS OTP abuse across all 3 regions:** An attacker exploits a 1-second cross-region sync delay to blast `/v1/notify/otp` simultaneously in `us-east`, `eu-west`, and `ap-south` (trying to burn 3x the global quota and rack up SMS costs).

Adapt your design for the remaining 25 minutes:
- How does your rate limiter absorb **300,000 req/sec on one hot key** (`key_ent_01`) without melting a single Redis shard or spiking p99 latency above 3 ms for healthy merchants?
- What happens during the **12-second Redis primary failover** for both normal checkout traffic (fail-open + safety) and security-sensitive `/v1/login` / `/v1/notify/otp` endpoints (fail-closed / strict local cap)?
- How do you bound cross-region overshoot on `/v1/notify/otp` without adding 150 ms of cross-region WAN RTT to every request?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes calling a single global Redis with `INCR` + `EXPIRE` on every request without asking about latency (<3 ms), multi-region RTT, hot keys, fail-open vs fail-closed rules, or algorithm boundary spikes.
- **Acceptable:** Clarifies QPS, latency target, token bucket vs sliding window, Redis clustering, and fail-open behavior before designing.
- **Senior:** Quickly separates the hard requirements: <3 ms p99 (forbids cross-region synchronous calls), hot-key skew (150k-300k checks/sec on one key defeats naive single-shard Redis), two accuracy classes (5% overshoot OK vs <1% strict anti-abuse), fail-open vs fail-closed per route, and shadow mode for safe rule rollouts.

### Area 2: Numbers
- **Weak:** Estimates Redis cluster size only by memory (256 MB) while ignoring single-key CPU/RPS bottlenecks and network round-trip budgets.
- **Acceptable:** Computes 400k RPS / 1M checks/sec globally, ~500k checks/sec in `us-east`, ~256 MB active state, and notes that one Redis core tops out around ~80k-100k ops/sec.
- **Senior:** Connects throughput math directly to the hot-key and hybrid-batching design:
  - **Single-key ceiling:** One Redis shard handles ~80k-100k Lua/atomic ops/sec; `route:/v1/checkout` (150k/sec) and `key_ent_01` (300k/sec storm) **cannot** send 1 Redis RPC per request!
  - **Batching / local-quota math:** Across 300 `wren-proxy` pods in `us-east`, if each proxy batches counter flushes every 50-100 ms (or leases token batches of e.g. 50-200 tokens from Redis), 300,000 req/sec collapses to **~3,000 to 6,000 Redis ops/sec** (50x-100x reduction!) while keeping proxy hot-path latency under **0.2 ms**!
  - **Cross-region SMS OTP math (minute 20):** With 3 regions, splitting a global quota of `N` into regional sub-quotas (e.g., `N/3` dynamically rebalanced or strict token-leasing per region) bounds global overshoot tightly even under simultaneous 3-region attack without any WAN call on the hot path.

### Area 3: Design
- **Weak:** Synchronous remote call from every proxy to a single unsharded Redis on every request, using non-atomic `GET` then `INCR` (race condition) and fixed-window counters (2x boundary spike).
- **Acceptable:** Uses sharded Redis Cluster with atomic Lua scripts (token bucket or sliding-window counter), Envoy/gRPC rate-limit service, and local fallback when Redis is unavailable.
- **Senior:** Designs a **two-tier hybrid (local proxy + regional coordinator)** architecture:
  - **Tier 1 (In-Proxy Local Evaluator inside `wren-proxy`):** Evaluates rules in microseconds using local token buckets / **leased token quotas** + **micro-batched async sync** (every 50-100 ms) with the regional coordinator for standard traffic (95%) and hot keys. Enforces an immediate local hard cap when a key is already known-exhausted (zero Redis traffic once denied!).
  - **Tier 2 (Regional Sharded Redis / In-Memory Coordinator):** Uses atomic Lua scripts (token bucket or sliding-window log/counter) for strict regional limits (5%) and leases token chunks to proxies. Sharded by key hash; hot keys never hit Redis per request because Tier 1 coalesces increments and caches `DENY` state until window reset!
  - **Control Plane:** Stores rules in Git/DB with schema + bounds validation, pushes versioned rule bundles to proxies and coordinators within 10s (supports `shadow` dry-run mode), and runs completely off the request hot path.
  - **Global Quota Sync:** Lightweight async regional gossip/aggregator (every 1-2s) dynamically adjusts regional quota shares for global limits, while strict anti-abuse endpoints (`/v1/notify/otp`) use **pre-allocated regional quota leases** (or route OTP generation through a sticky home region) so 3-region concurrent blasts cannot multiply the global budget by 3x.

### Area 4: Failure and Recovery
- **Weak:** Lets Redis failover return 500s to all checkout traffic, or fails open on `/v1/login` and `/v1/notify/otp`, or lets 300k req/sec on `key_ent_01` melt the Redis shard.
- **Acceptable:** Fails open on checkout during Redis outage, fails closed on login/OTP, and uses local caching to reduce Redis load.
- **Senior:** Solves all three minute-20 crises cleanly:
  - **300k req/sec hot-key storm (`key_ent_01`):** Because Tier 1 in `wren-proxy` caches `DENY` decisions (negative caching until the next token refill/reset) and micro-batches/leases tokens, once `key_ent_01` exhausts its quota, all 300 proxy pods reject the 300k req/sec **100% locally in RAM in <0.1 ms** with almost zero traffic hitting Redis!
  - **12-second Redis primary failover:** Proxies use tight 2-3 ms Redis RPC timeouts + circuit breakers (no connection-pool pileup!). For standard APIs (`phoenix-checkout`), proxies switch cleanly to **local per-proxy fallback token buckets** (configured as `global_limit / active_proxy_count * safety_factor`, not unlimited fail-open!) so legitimate traffic flows while still blocking a flood. For strict security endpoints (`/v1/login`, `/v1/notify/otp`), proxies switch to **strict low local cap or fail-closed** per route policy.
  - **3-region simultaneous OTP blast:** Never give all 3 regions 100% of the global SMS quota simultaneously! Assign strict **partitioned regional token leases** (e.g., `us-east` gets 50%, `eu-west` 30%, `ap-south` 20%, borrowing unused tokens only via lease renewal from a global quota allocator) OR pin strict per-phone-number OTP checks to a deterministic home region (`hash(phone) % regions`) since SMS sending already tolerates 100 ms latency.

### Area 5: Trade-Offs and Communication
- **Weak:** Treats all rate limits as needing exact global linearizability, or ignores the difference between fixed window, sliding window, and token bucket.
- **Acceptable:** Explains fixed window vs sliding window vs token bucket, fail-open vs fail-closed, and local vs centralized counters.
- **Senior:** Clearly explains why **local negative caching + token leasing** defeats hot-key storms while trading tiny bounded overshoot (<5%) for 50x lower Redis load and <1 ms latency; distinguishes **fail-open with local safety cap** from naive unlimited fail-open (which invites DDoS during Redis maintenance); and avoids metric cardinality explosions by aggregating Prometheus metrics by `rule_id` rather than `api_key`/`client_ip`.

### What Separates a Senior Answer from an Acceptable One
- **Negative caching + local quota leasing on hot keys:** Acceptable answers put Redis Cluster in front of everything. Senior answers know 300k req/sec on one key melts any single Redis shard and solve it by batching/leasing tokens and caching `DENY` locally in `wren-proxy`.
- **Degraded local fallback vs naive fail-open:** Acceptable answers say "fail open when Redis is down." Senior answers distinguish **local fallback rate limiting** (`limit / N_proxies`) from unlimited fail-open, and apply **fail-closed** selectively to `/v1/login` and `/v1/notify/otp`.
- **Cross-region quota partitioning for strict anti-abuse:** Senior answers show that 1s async gossip lets an attacker burn 3x quota across 3 regions, and fix it with partitioned regional leases or home-region routing for latency-tolerant endpoints like SMS OTP.
- **Non-atomic race prevention:** Senior answers use atomic Redis Lua scripts (or single-threaded actor shards) and sliding-window/token-bucket math rather than `GET` + `INCR` + `EXPIRE` race conditions.
- **Cardinality-safe observability:** Senior answers explicitly forbid putting `api_key` or `client_ip` into Prometheus metric labels.

### Five Hard Follow-Up Questions

1. **Change control:** Security wants to tighten the `/v1/checkout` rate limit for all 50,000 merchants from 1,000 RPS to 200 RPS. How do you deploy that rule without accidentally returning HTTP 429 to Ledger's top 20 legitimate enterprise merchants?
   - *Strong answer:* Deploy the new rule in **`shadow` (dry-run) mode** first for 24-48 hours, recording `would_deny` metrics and sampling affected merchant IDs into logs. Identify legitimate high-volume merchants who exceed 200 RPS, assign them explicit enterprise tier overrides, then roll out enforcement progressively (canary PoP/proxies -> 10% -> 100%) with automated alerting on 429 spikes.

2. **Blast radius:** A misconfigured rule accidentally sets `limit: 0` on `route:/v1/payments`, or a Redis Cluster node enters a slow-response gray failure (taking 500 ms instead of refusing connections). How do you bound the blast radius?
   - *Strong answer:* Enforce control-plane schema guardrails (reject `limit == 0` unless an explicit `emergency_block: true` flag and two-person approval are set; cap max % of traffic a single rule change can reject via canary gate). For Redis gray failures, enforce strict **2-3 ms per-RPC timeouts** and a per-shard circuit breaker in `wren-proxy` so slow Redis responses trip immediately into local fallback instead of stalling 300 proxy pods for 500 ms per request.

3. **Rollback:** A new rate-limiter rule bundle or Lua script release causes false 429s across 30% of `eu-west` traffic. How do you detect it and roll back within 30 seconds?
   - *Strong answer:* Alert on sudden jumps in `429` ratio per route/tier (comparing against rolling baseline). Because rule bundles are immutable, versioned, and cached locally on every `wren-proxy` pod, trigger a single control-plane pointer revert to version `N-1` (propagating in <10s), or flip the offending rule to `shadow` mode immediately while investigating.

4. **Redis memory exhaustion under IP rotation:** A botnet rotates through 50 million spoofed/residential IPs in 1 minute, trying to OOM your 1 GB Redis cluster with 50 million per-IP keys. How do you defend against key-space exhaustion?
   - *Strong answer:* First, strip untrusted `X-Forwarded-For` headers at the edge and apply `/24` IPv4 (and `/56` IPv6) subnet-level rate limits alongside per-IP limits. Second, configure Redis with `maxmemory` + `volatile-ttl` / `allkeys-lru` eviction (so it never OOM-crashes), use short TTLs (10-60s) on anonymous IP buckets, and use probabilistic structures (Count-Min Sketch or Bloom filter to only allocate full Redis keys for IPs seen >K times in the local proxy!).

5. **Client fairness and retry amplification:** When legitimate clients receive HTTP `429`, poorly written SDKs retry immediately in a tight loop, turning a 10% overload into a 5x traffic storm. How should the rate-limiting service help prevent retry storms?
   - *Strong answer:* Always return standards-compliant `Retry-After` headers **with randomized jitter** (so 10,000 throttled clients do not all retry at the exact same millisecond), include `X-RateLimit-Limit`, `X-RateLimit-Remaining`, and `X-RateLimit-Reset` headers so SDKs back off proactively, and apply adaptive **cost-based / progressive penalty buckets** for clients that ignore `Retry-After` and keep hammering.

### Prove It

Build and test the core rate-limiting and traffic-control mechanics from this design in the matching `dayzero` labs:
- **Lab 16 (`labs/edge-proxy`):** Build `wren-proxy` with token-bucket rate limiting, timeouts, retries, and circuit breaking (`make start LAB=edge-proxy`).
- **Lab 24 (`labs/traffic-under-control`):** Configure Istio/Envoy traffic routing, local/global rate limits, and resilience policies (`make start LAB=traffic-under-control`).
<!-- /dayzero:scoring -->