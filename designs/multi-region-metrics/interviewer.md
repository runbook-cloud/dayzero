# Interviewer Guide: A Metrics Platform for Many Regions

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-ingestion | aliases: scale, volume, samples, series, ingestion, write, qps, throughput, active series, how many
Ledger scrapes roughly 60 million active time series across 6 regions (Americas: `us-east`, `us-west`; Europe: `eu-west`, `eu-central`; Asia-Pacific: `ap-south`, `ap-northeast`), averaging 10 million active series per region. Default scrape interval is 15 seconds, producing ~4 million samples per second globally (~670,000 samples/sec per region). Each sample averages ~1.5 to 2 bytes compressed in TSDB blocks (after Gorilla/XOR encoding) and ~16 to 24 bytes in memory before compaction. Ledger expects 2.5x growth over 24 months.

### topic: query-patterns-and-latency | aliases: query, queries, promql, read, latency, dashboards, grafana, p99, sla, slo
Read traffic is roughly 2,500 PromQL queries per second globally: 75% are automated recording-rule and alert evaluations (every 15 to 60 seconds, mostly 5m to 6h windows), 20% are interactive Grafana dashboards (last 1h to 24h), and 5% are ad-hoc incident or capacity queries spanning 7 to 90 days. Target query latency is p95 <= 1.5 seconds for recent (<24h) regional queries and p95 <= 5 seconds for global cross-region queries over 30 days.

### topic: retention-and-downsampling | aliases: retention, storage, history, downsampling, rollup, object storage, s3, compaction, duration
Raw 15-second resolution data must be retained for 30 days. Downsampled 5-minute resolution data (min, max, sum, count) must be retained for 90 days, and 1-hour resolution data for 13 months to support year-over-year peak capacity planning. Object storage (S3/GCS-compatible) is available in every region.

### topic: alerting-and-reliability | aliases: alerting, alerts, slo, burn rate, ruler, alertmanager, availability, uptime, paging
Roughly 18,000 recording rules and 6,000 alerting rules run across the platform, including multi-window SLO burn-rate alerts for `phoenix-checkout` and `phoenix-payments`. Alert evaluation availability SLO is 99.99%: a failure of a central query frontend or cross-region WAN link must NOT stop regional alerts from firing. End-to-end alert detection latency (scrape to Alertmanager notification) must stay under 60 seconds at p99.

### topic: multi-tenancy-and-cardinality | aliases: cardinality, tenancy, tenants, labels, quotas, limits, noisy neighbor, oom, explosion, isolation
90 internal teams emit metrics into the platform under tenant IDs. Last quarter, a `phoenix-api` release accidentally added a `request_id` label, creating 12 million new series in 4 minutes and OOM-killing shared ingesters across `us-east`. The platform must enforce per-tenant active-series limits, ingestion rate limits, max labels per series, and label-value length caps so one tenant cannot degrade others.

### topic: regions-and-wan | aliases: regions, multi-region, wan, cross-region, bandwidth, network, partition, global view, federation
Cross-region WAN bandwidth is expensive (~$0.02/GB) and experiences 1 to 5 minute brownouts several times a month. Shipping all 4 million raw samples/sec to one central region is explicitly rejected on both cost and failure-domain grounds. Metrics must stay stored in their home region, with global queries fanning out to regional query endpoints and degrading gracefully (returning partial results with an explicit warning) when one region is unreachable.

### topic: write-path-and-ha | aliases: ha, replication, durability, remote write, agent, scraper, prometheus, otel, failover, az
Each Kubernetes cluster runs a lightweight scraper (Prometheus Agent or OpenTelemetry Collector) that buffers locally on disk (up to 2 hours of WAL) and pushes via Prometheus Remote Write (Snappy/Zstd compressed batches) to the regional ingestion endpoint. Regional ingestion runs across 3 availability zones with replication factor 3 (quorum write of 2) for in-memory head blocks before flushing immutable 2-hour TSDB blocks to regional object storage.

### topic: data-freshness-and-consistency | aliases: freshness, lag, consistency, deduplication, duplicate, ha pairs, out of order
Ingested samples must be queryable within 10 seconds of scrape time at p99. Clusters run HA scraper pairs (2 replicas scraping the same targets), so the ingestion layer must deduplicate HA replicas without doubling active series or inflating `rate()` counters. Out-of-order samples arriving up to 10 minutes late (for example after a brief cluster disconnect) must be accepted without dropping the batch.

### topic: security-and-compliance | aliases: security, auth, rbac, tenant isolation, tls, mtls, pii, compliance, audit
All cluster-to-region Remote Write traffic uses mTLS with short-lived workload identity bound to the tenant and cluster ID. Query APIs enforce tenant-scoped RBAC via Ledger OIDC so teams can query their own metrics and shared platform infrastructure metrics, but cannot read another tenant's business metrics. Metrics must never contain PII (no raw email, card numbers, or user IDs); cardinality and regex relabeling guardrails help catch accidental leaks.

### topic: cost-and-team | aliases: cost, budget, team, operations, maintenance, deploy, upgrades, scale down
A 7-engineer observability platform team operates the metrics stack. Normal upgrades of ingesters, queriers, and rulers must happen during business hours with zero dropped alerts and zero gaps in dashboards. Storage and cross-AZ network transfer are the top two cost drivers; the team has a strict budget ceiling requiring zone-aware routing where possible and aggressive compaction/downsampling.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Black Friday traffic hits Ledger, and three things happen simultaneously in `us-east`:
1. **Cardinality bomb:** A `phoenix-checkout` hotfix accidentally attaches a dynamic `cart_uuid` label to HTTP latency histograms (12 buckets per series), attempting to create **40 million new series in 3 minutes** -- 4x the entire region's steady-state active series.
2. **Regional WAN partition:** A fiber cut isolates `eu-west` from `us-east` for 45 minutes while global executive dashboards and cross-region SLO alerts are running.
3. **Query storm:** 400 engineers open Grafana during the incident, firing heavy 7-day `histogram_quantile` queries across all 6 regions at 5x normal read QPS.

Adapt your design for the remaining 25 minutes:
- How does your ingestion path survive the 40M-series cardinality bomb without OOM-killing `us-east` ingesters or losing `phoenix-payments` metrics and alerts?
- How do regional and global alerts behave during the 45-minute `eu-west` WAN partition (no false pages, no missed regional pages)?
- How do you stop 400 engineers' heavy 7-day queries from starving alerting rules and crashing query nodes?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes one giant central Prometheus or ships all raw samples to a single region without asking about active series count, retention/downsampling, multi-tenancy, WAN cost, or alert independence.
- **Acceptable:** Asks about samples/sec, active series, retention windows, query latency, and basic HA replication before designing.
- **Senior:** Quickly uncovers the real constraints: 60M active series / 4M samples/sec across 6 regions, WAN cost forbidding centralized raw ingestion, 99.99% alert independence from central query failures, HA scraper deduplication, out-of-order ingestion, and per-tenant cardinality isolation.

### Area 2: Numbers
- **Weak:** Picks random cluster sizes with no math for memory per active series, TSDB block storage, or cross-AZ/WAN transfer.
- **Acceptable:** Computes basic ingestion rate (~4M samples/sec globally, ~670k/sec per region) and raw storage (~4M x 2 bytes x 86,400 s = ~690 GB/day globally, ~21 TB for 30 days raw).
- **Senior:** Connects memory, storage, and failure math directly to architecture:
  - **Ingester RAM:** 10M active series/region x RF=3 = 30M in-memory series/region; at ~6 to 10 KB per active series in TSDB head (labels + chunks + inverted index), that is **~180 to 300 GB RAM per region** (e.g., 12 to 20 ingesters with 32 GB RAM each, leaving headroom for churn and compaction).
  - **Object storage:** ~690 GB/day raw x 30 days = ~21 TB raw; 5m downsampling (20x fewer points, 4 aggregates) adds ~3 TB for 90 days; 1h downsampling for 13 months adds <1 TB; total ~25 TB globally (cheap on object storage).
  - **Cardinality bomb math (minute 20):** 40M new series x 8 KB = **~320 GB of sudden RAM demand** in 3 minutes -- guaranteed OOM without hard per-tenant series caps at the distributor/ingester boundary.

### Area 3: Design
- **Weak:** Single monolithic Prometheus per region with local SSDs and manual federation, no tenant limits, and dashboards sharing the same query path as alerting rules.
- **Acceptable:** Proposes a distributed TSDB architecture (Mimir/Thanos/Cortex-style) with cluster-side Remote Write agents, distributors, replicated ingesters flushing 2h blocks to object storage, compactors/downsamplers, store-gateways, and a global query frontend.
- **Senior:** Designs clean isolation across write, read, and alert paths:
  - **Regional autonomy:** Full ingestion, storage, compaction, and **regional Ruler + Alertmanager** run inside each of the 6 regions so WAN outages never break local alerts.
  - **Write path:** Cluster Prometheus Agent (2h disk WAL) -> regional Distributor (HA replica dedupe via cluster/replica labels, tenant auth, per-tenant rate & series limits, label cardinality checks) -> consistent-hash ring to RF=3 Ingesters across 3 AZs -> 2h TSDB blocks flushed to regional object storage -> Compactor (dedupe, merge, 5m/1h downsampling).
  - **Read path:** Regional Query Frontend (query splitting by time range, result caching, per-tenant fair-queueing) -> Queriers (fan-out to Ingesters for recent <2h + Store-Gateways with index/chunk caches for historical object-storage blocks). Global Query Frontend fans out to regional frontends with partial-response headers.
  - **Alerting isolation:** Dedicated Ruler + Querier pool (separate from interactive Grafana queriers) evaluates regional recording/alert rules locally; global cross-region rules evaluate over pre-computed regional recording rules rather than raw series.

### Area 4: Failure and Recovery
- **Weak:** Ignores OOM risks from cardinality spikes, assumes cross-region links never partition, and lets slow Grafana queries share resources with alerting.
- **Acceptable:** Mentions per-tenant series caps, query timeouts, and local WAL buffering on cluster scrapers during outages.
- **Senior:** Addresses every failure mode concretely:
  - **Cardinality bomb defense:** Enforce hard per-tenant `max_global_series_per_user`, `max_global_series_per_metric`, and `ingestion_rate` caps in Distributors/Ingesters (plus optional shuffle-sharding so each tenant only maps to a subset of ingesters, bounding blast radius even if a limit is misconfigured). Reject excess `phoenix-checkout` series with HTTP 429 and fire an immediate meta-alert to the team while keeping `phoenix-payments` 100% intact.
  - **WAN partition:** Regional Rulers continue firing local SLO alerts to regional Alertmanager mesh (or regional paging fallback); Global Query Frontend returns partial responses with explicit `X-Partial-Region: eu-west` warnings instead of failing whole dashboards, and global meta-alerts distinguish "region unreachable" from "service down" to avoid false pages.
  - **Query storm defense:** Separate Grafana interactive querier pool from Ruler querier pool; split 7-day queries into 24-hour cached sub-queries in Query Frontend; enforce per-tenant query concurrency, max samples scanned, and query timeouts; pre-compute heavy `histogram_quantile` SLIs via recording rules.

### Area 5: Trade-Offs and Communication
- **Weak:** Recites component names without justifying why, or pivots chaotically when the Black Friday scenario hits.
- **Acceptable:** Explains pull vs push (scrape locally, Remote Write regionally), local disk vs object storage, and why raw metrics stay regional.
- **Senior:** Clearly articulates rejected alternatives (why centralizing 4M samples/sec wastes ~$15k+/month in WAN egress and creates a global SPOF; why Thanos sidecar pull breaks down across hundreds of private clusters vs Remote Write push with local WAL; why shuffle-sharding trades slightly lower bin-packing for hard tenant isolation) and stays calm and structured under the 20-minute twist.

### What Separates a Senior Answer from an Acceptable One
- **Shuffle-sharding + per-metric caps:** Acceptable answers say "set a tenant limit." Senior answers combine per-tenant + per-metric active series caps with **shuffle-sharding** (assigning each tenant to e.g. 4 of 20 ingesters) so even a misconfigured limit cannot OOM the entire region's ingesters.
- **Strict Ruler vs Grafana isolation:** Senior answers never let 400 engineers running 7-day PromQL queries compete for CPU or memory with the Ruler evaluating 99.99% SLO burn-rate alerts.
- **HA scraper deduplication:** Senior answers explicitly handle dual Prometheus Agents per cluster (electing one active replica per cluster/time window at the Distributor) so `rate()` and `increase()` do not double-count or create jagged counters.
- **Query splitting + caching + recording rules:** Senior answers explain how a 7-day query is split into cacheable 24-hour chunks at the Query Frontend and why heavy histograms must be pre-aggregated into recording rules.
- **Partial-response semantics over WAN partitions:** Senior answers design regional autonomy first and explicitly prevent "missing region" from masquerading as "zero traffic" or "100% errors" in global alerts.

### Five Hard Follow-Up Questions

1. **Change control:** You need to roll out a new version of the Distributor and Ingester binaries (and updated per-tenant cardinality limits) across all 6 regions without losing in-memory head-block data or creating gaps in SLO alert evaluations. How do you stage and execute that rollout?
   - *Strong answer:* Roll out by region (staging -> canary region -> remaining regions), one availability zone at a time, using an immutable release bundle. Before terminating an ingester pod, rely on RF=3 quorum (2 remaining replicas serve writes/reads) OR flush/transfer its in-memory WAL/head blocks cleanly during graceful shutdown, and wait for ring handoff and `HEALTHY` state before moving to the next pod. For tenant limit changes, run new limits in **audit/dry-run mode** first (emitting `limit_would_exceed` metrics) before enforcing hard rejections so you do not accidentally break a legitimate tenant's alerts.

2. **Blast radius:** Suppose `phoenix-checkout` has a raised series limit for Black Friday, and the `cart_uuid` bug still slips under the tenant's global cap by hitting one specific metric. How do you contain the blast radius to `phoenix-checkout` alone?
   - *Strong answer:* Combine three layers: (1) **shuffle-sharding** so `phoenix-checkout` only writes to a small deterministic subset of ingesters (e.g., 4 out of 20), leaving 80% of the fleet untouched; (2) **per-metric series caps** (`max_series_per_metric`) that trip much earlier than the tenant-wide cap when one histogram explodes; and (3) **edge relabeling / drop rules** in the cluster Prometheus Agent or Distributor config that can hot-drop a specific offending label (`cart_uuid`) within seconds without redeploying `phoenix-checkout`.

3. **Rollback:** A new Compactor release has a bug that writes corrupted index files for newly compacted 2-hour blocks in `us-east`, causing 24-hour queries to fail. How do you detect it, stop the corruption, and roll back cleanly?
   - *Strong answer:* Alert on compactor error rates, block validation checksum failures, and store-gateway block-load failures. Immediately pause the Compactor deployment (ingestion and recent <2h queries continue unaffected because raw 2h blocks from ingesters remain immutable in object storage). Roll back the Compactor binary to the previous version, mark the corrupted compacted blocks for deletion (retaining the original immutable source 2h blocks, which should have a delayed deletion window such as 24 to 48 hours after compaction specifically for this rollback safety!), and re-run compaction cleanly from the intact source blocks.

4. **Cross-AZ cost vs durability:** Cross-AZ data transfer for RF=3 ingestion and query fan-out is eating 40% of your cloud bill. How do you cut cross-AZ transfer without sacrificing single-AZ failure durability?
   - *Strong answer:* Keep RF=3 across 3 AZs for write durability (required to survive an AZ loss without losing the last 2 hours of in-memory data), but enable **zone-aware replication** and **zone-aware read routing**: Distributors batch and compress Remote Write payloads before forwarding; Queriers prefer reading from the local-AZ ingester replica and local-AZ store-gateway cache; and object storage reads/writes stay within regional endpoints (zero cross-AZ charge on most clouds).

5. **Alerting under partial failure:** If the regional Ruler itself crashes or lags behind by 5 minutes during an incident, how do operators know their alerting pipeline is blind rather than thinking everything is green?
   - *Strong answer:* Run a **dead-man's-switch (Watchdog) alert** evaluated continuously by every regional Ruler and routed to an independent external heartbeat monitor (PagerDuty/external ping). Pair it with meta-monitoring on Ruler evaluation duration, missed evaluation cycles, ingestion lag (`now() - max_timestamp`), and remote-write queue backlog from cluster agents so blindness pages the observability on-call within 2 minutes.

### Prove It

Build and test the core observability and alerting mechanics from this design in the matching `dayzero` labs:
- **Lab 7 (`labs/slo-and-alerts`):** Instrument SLIs, multi-window SLO burn-rate alerts, logs, traces, and events (`make start LAB=slo-and-alerts`).
- **Lab 19 (`labs/metrics-that-answer-questions`):** Instrument services, write production PromQL histogram and rate queries, and configure Prometheus alerting (`make start LAB=metrics-that-answer-questions`).
<!-- /dayzero:scoring -->