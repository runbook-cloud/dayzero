# Interviewer Guide: A Log Platform with Cheap Long-Term Storage

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: volume-and-ingestion | aliases: scale, volume, size, ingestion, throughput, gb, tb, events, lines, traffic, how much
Ledger generates roughly 40 TB of raw uncompressed logs per day across 3 geographic regions (~460 MB/sec average, peaking at 1.8 GB/sec during weekday traffic spikes or incident error storms). Average log line size is ~800 bytes (structured JSON with timestamp, service, cluster, namespace, level, `trace_id`, and message fields), totaling ~50 billion log lines per day. Roughly 85% are application and ingress logs; 10% are Kubernetes/system logs; 5% (~2 TB/day) are regulated financial and security audit logs.

### topic: query-patterns-and-latency | aliases: query, queries, search, latency, read, incident, trace, grep, p95, sla
Roughly 90% of queries search the last 15 minutes to 24 hours, filtered by `service`, `cluster`, `namespace`, `level`, or `trace_id` (jumping from a trace or alert straight to logs). Target latency for these hot queries is p95 <= 3 seconds. About 8% of queries span 2 to 30 days (postmortems, debugging regressions) with p95 <= 15 seconds acceptable. The remaining 2% are compliance or forensic queries spanning 30 days to 7 years, where asynchronous execution taking 1 to 10 minutes is acceptable.

### topic: retention-and-tiers | aliases: retention, storage, archive, cold, hot, warm, s3, object storage, glacier, compliance, years
Retention requirements vary by log class:
- Application and debug logs (85%): 7 days hot/fast search, 30 days warm, then deleted.
- Infrastructure and Kubernetes audit logs (10%): 14 days hot, 90 days warm, 1 year cold archive.
- Financial and security audit logs (5%, ~2 TB/day raw): 30 days fast search, then **7 years immutable WORM** (Write-Once-Read-Many) archive for regulatory audits.
JSON logs compress roughly 6x to 8x with Zstd (40 TB/day raw -> ~5.5 to 6.5 TB/day compressed in object storage).

### topic: indexing-and-cost-goal | aliases: cost, budget, index, indexing, full text, labels, loki, clickhouse, parquet, elasticsearch
The current Elasticsearch cluster costs ~$180,000/month because full-text inverted indexes expand raw logs by 1.5x to 2x on attached SSDs and require massive JVM RAM. Leadership wants to cut total log platform spend by at least 65% while supporting 2x volume growth. Full-text indexing of every JSON key is NOT needed for application logs; indexing low-cardinality metadata labels (`region`, `cluster`, `service`, `env`, `level`) plus fast parallel scan (or Bloom filters / columnar Parquet for `trace_id` and `request_id`) meets 95% of engineer workflows.

### topic: durability-and-delivery | aliases: durability, loss, delivery, at least once, audit, buffer, drop, backpressure, reliability
Durability requirements differ sharply by class:
- Regulated financial and security audit logs (5%): **zero silent data loss** (RPO = 0 once acknowledged by the ingestion tier, cryptographic checksums, WORM object lock). Backpressure must spill to disk or durable queue rather than dropping.
- Application debug/info logs (85%): best-effort under extreme saturation -- shedding `DEBUG` logs or sampling noisy repeat errors is explicitly preferred over crashing `phoenix-*` pods or dropping `ERROR`/audit logs.

### topic: ingestion-pipeline-and-agents | aliases: agents, collector, otel, fluentbit, daemonset, kafka, queue, shipping, pipeline
Every Kubernetes node runs an OpenTelemetry Collector (or Fluent Bit) DaemonSet tailing container stdout/stderr with a bounded local disk buffer (2 GB per node). Shipping directly to storage without a durable buffer caused data loss during past storage upgrades; a regional durable queue (Kafka/Redpanda) or replicated ingester WAL is available. End-to-end ingestion lag from container stdout to searchable must stay under 15 seconds at p99 for hot logs.

### topic: pii-and-security | aliases: pii, redaction, security, privacy, gdpr, pci, masking, encryption, rbac, access
Logs occasionally leak sensitive fields (credit card PANs, auth tokens, customer emails) due to application bugs. The ingestion pipeline must scrub known secret/PAN patterns before persistence, encrypt data in transit (TLS) and at rest (KMS), and enforce tenant/service-level RBAC so engineers cannot read `phoenix-payments` audit logs without explicit audit-role membership. Compliance also requires supporting GDPR deletion for non-audit application logs when a customer record is accidentally logged.

### topic: multi-tenancy-and-quotas | aliases: tenancy, tenants, noisy neighbor, quotas, rate limit, debug, runaway, logging storm
Last month, a `phoenix-worker` retry loop logged stack traces at 120 MB/sec from a single deployment, saturating the ingestion pipeline for 40 minutes and delaying `phoenix-payments` logs. The platform needs per-service ingestion rate limits, adaptive `DEBUG` shedding, and separate pipelines/quotas for regulated audit logs vs general application logs.

### topic: regions-and-ha | aliases: regions, multi-region, ha, failover, az, disaster recovery, wan, cross-region
Logs are produced in 3 regions (`us-east`, `eu-west`, `ap-south`). Due to EU data residency rules, `eu-west` logs must stay stored in `eu-west` and never replicate to `us-east`. Each region runs across 3 availability zones and must tolerate a full AZ failure with zero ingestion downtime.

### topic: team-and-operations | aliases: team, operations, oncall, maintenance, schema, unstructured, json
A 6-engineer observability team operates the logging stack. Product teams frequently change JSON field names without warning (schema drift), so rigid per-field schemas that reject unknown fields will break application logging.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Two events hit Ledger in the same afternoon:
1. **Runaway log storm (10x spike):** A bad deploy in `phoenix-worker` enters a tight panic-and-retry loop in `us-east`, generating **15 GB/sec of raw logs** (nearly 10x regional peak) while an unrelated `phoenix-payments` checkout outage starts at the exact same minute. Engineers urgently need `phoenix-payments` logs by `trace_id` within 5 seconds.
2. **Urgent regulatory audit + PII leak:** Legal notifies you that (a) a regulator demands all `phoenix-payments` audit logs matching 50 specific `transaction_id` values from **18 months ago** within 2 hours, and (b) a bug in `phoenix-notify` wrote raw customer email addresses into application logs over the last 3 days in `eu-west` and they must be purged without wiping all `eu-west` logs.

Adapt your design for the remaining 25 minutes:
- How do you isolate the 15 GB/sec `phoenix-worker` log storm so `phoenix-payments` logs stay searchable under 5 seconds and zero audit logs are lost?
- How do you search 18-month-old cold archive logs for 50 `transaction_id` values in under 2 hours without keeping 7 years of data in hot storage?
- How do you surgically purge leaked PII from immutable object-storage chunks in `eu-west` while preserving WORM immutability on financial audit logs?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes keeping Elasticsearch with smaller instances or dumping raw text files into S3 without clarifying log classes (audit vs app), query patterns, EU residency, cost target, or PII rules.
- **Acceptable:** Clarifies daily volume (40 TB/day), retention tiers (7d/30d/7y), query latency targets, and the difference between hot search and cold archive.
- **Senior:** Separates the two fundamentally different workloads early -- **regulated financial audit logs** (5%, RPO=0, 7-year WORM) vs **high-volume application logs** (85%, cost-sensitive, sheddable `DEBUG`) -- and nails down EU data residency, schema drift, `trace_id` lookup patterns, and noisy-neighbor protection.

### Area 2: Numbers
- **Weak:** Estimates storage without compression ratios, ignores peak vs average ingestion, or overlooks scan bandwidth needed for cold queries.
- **Acceptable:** Computes 40 TB/day raw -> ~6 TB/day compressed (at ~7x Zstd), ~42 TB for 7 days hot, ~180 TB for 30 days, and ~2 TB/day raw (~285 GB/day compressed -> ~730 TB over 7 years) for audit logs.
- **Senior:** Uses numbers to drive storage format and compute sizing:
  - **Ingestion:** 460 MB/sec avg, 1.8 GB/sec normal peak, **15 GB/sec storm** -> proves why per-service edge rate limiting + tiered Kafka topics are essential (you cannot economically over-provision the central ingest tier 10x for one runaway deployment).
  - **Cost math:** ~6 TB/day x 30 days = ~180 TB on S3 Standard (~$4,100/month) + ~730 TB 7-year audit archive on Glacier Instant/Deep Archive (~$700 to $3,000/month) vs ~$180,000/month Elasticsearch SSD cluster -- easily beats the 65% cost reduction target.
  - **18-month audit query math (minute 20):** 2 TB/day raw audit -> ~285 GB/day compressed Parquet/chunks. Scanning 1 day of `phoenix-payments` audit logs (maybe 50 to 100 GB compressed) with partition pruning (`date`, `service`) + Parquet min/max or Bloom filter on `transaction_id` scans <5 GB and finishes in seconds to minutes via serverless/ephemeral query workers (Athena/Trino/DuckDB/Loki querier fan-out).

### Area 3: Design
- **Weak:** Single shared Elasticsearch cluster or unpartitioned gzip files in S3 with no label indexing, no audit separation, and no edge throttling.
- **Acceptable:** Proposes an object-storage-backed log system (Loki-style indexed labels + compressed chunks, or ClickHouse/Parquet) with OTel Collector DaemonSets, Kafka buffer, object storage lifecycle policies, and separate retention buckets.
- **Senior:** Designs a tiered, cost-optimized, tenant-isolated architecture per region (respecting EU residency):
  - **Collection & Edge Guardrails:** Node OTel Collector DaemonSet with PII/PAN regex redaction, **per-pod/per-service rate limiting** (dropping `DEBUG` first, never blocking container stdout), and separate routing for `audit` vs `app` streams.
  - **Split Ingestion & Buffering:** Two isolated Kafka/stream pipelines per region: (1) **Audit lane** (RF=3, `acks=all`, dedicated quota, zero shedding, SHA-256 manifest + S3 Object Lock WORM) and (2) **App lane** (per-tenant token buckets, backpressure shedding `DEBUG` before `INFO`/`ERROR`).
  - **Storage Format:** Low-cardinality label index (`region`, `cluster`, `service`, `level`) + Zstd-compressed chunks or **time/service-partitioned Parquet files** in regional object storage, with **Bloom filters on high-cardinality lookup keys (`trace_id`, `transaction_id`)** so exact-ID searches avoid full scans without paying full-text index cost.
  - **Query Tier:** Stateless parallel queriers reading hot in-memory/SSD ingester buffers (<2h) + regional object storage (2h to 30d) with NVMe chunk caching; separate **batch/ephemeral cold query engine** (e.g., Trino/Presto/Spark or dedicated replay workers) for 30d to 7y archive queries so forensic scans never impact live incident search.

### Area 4: Failure and Recovery
- **Weak:** Lets the 15 GB/sec `phoenix-worker` storm flood the shared buffer and starve `phoenix-payments`, or proposes deleting whole days of logs to remove leaked emails.
- **Acceptable:** Mentions rate-limiting `phoenix-worker`, keeping audit logs in a separate pipeline, and re-writing affected chunks to remove PII.
- **Senior:** Handles all three minute-20 failures cleanly:
  - **15 GB/sec storm:** Edge OTel Collector enforces per-container/per-service byte limits first (stopping 15 GB/sec at the source nodes before it even hits Kafka); Distributor enforces per-tenant quotas as a second defense; `phoenix-payments` runs on its own quota/lane so `trace_id` search stays under 5 seconds.
  - **18-month audit query in <2h:** Because audit logs are partitioned by `(service, year, month, day)` in Parquet/compressed chunks with `transaction_id` Bloom filters (and if stored in Glacier Flexible/Deep Archive, expedited retrieval or keeping a compact metadata/Bloom index in S3 Standard), ephemeral parallel workers scan only `phoenix-payments` partitions for the target date range and return all 50 transactions well within 2 hours.
  - **Surgical PII purge in `eu-west`:** Application logs live in a separate non-WORM bucket partitioned by `(service, day)`. Run a **compaction-and-rewrite job** over only the 3 days of `phoenix-notify` chunks in `eu-west`: stream chunks, redact/drop matching lines, write new clean chunks with updated index pointers, and delete the old chunks + invalidate caches -- leaving all other `eu-west` services and the WORM audit bucket untouched.

### Area 5: Trade-Offs and Communication
- **Weak:** Treats full-text search as non-negotiable despite the 65% cost target, or ignores the tension between immutable WORM storage and GDPR deletion.
- **Acceptable:** Explains index-less/label-indexed storage vs Elasticsearch full-text indexing and hot vs cold storage trade-offs.
- **Senior:** Explicitly balances cost, query speed, and compliance: explains why dropping full-text inverted indexes in favor of label indexing + `trace_id` Bloom filters + parallel object-storage scans cuts cost >70% while keeping incident search <3s; clearly separates mutable/rewritable app-log buckets (GDPR-compliant) from WORM audit buckets (regulator-compliant); and quantifies storage tier trade-offs (Glacier Instant Retrieval vs Deep Archive restore times for the 2-hour SLA).

### What Separates a Senior Answer from an Acceptable One
- **Two-lane architecture (Audit vs App):** Acceptable answers build one log pipeline. Senior answers physically separate regulated audit logs (5% volume, RPO=0, WORM) from application logs (85% volume, sheddable `DEBUG`, GDPR-rewritable) from collector to bucket.
- **Bloom filters on `trace_id` / `transaction_id`:** Senior answers solve the #1 weakness of label-only log systems (slow exact-ID lookups) cheaply using per-chunk/per-file Bloom filters instead of paying 2x SSD cost for full-text inverted indexes.
- **Defense at the edge:** Senior answers stop a 15 GB/sec runaway logger at the node DaemonSet (per-pod token bucket + `DEBUG` drop) rather than scaling Kafka and ingesters 10x to absorb garbage.
- **Cold-archive retrieval realism:** Senior answers check Glacier/archive restore SLAs (Deep Archive takes 12 hours, which would MISS the 2-hour regulator deadline!) and choose Glacier Instant Retrieval (or Expedited Flexible Retrieval + warm index) for financial audit archives.
- **Surgical GDPR rewrite:** Senior answers show how partitioning by `(service, day)` makes rewriting 3 days of `phoenix-notify` logs in `eu-west` cheap and surgical without breaking WORM audit logs.

### Five Hard Follow-Up Questions

1. **Change control:** You want to update the OTel Collector PII-redaction regex rules and per-service rate limits across all Kubernetes clusters. How do you roll that out without accidentally redacting valid `trace_id` fields or silently dropping `phoenix-payments` error logs?
   - *Strong answer:* Version redaction and rate-limit configs in Git with automated unit tests against a corpus of real anonymized `phoenix-*` log fixtures (verifying `trace_id`, `transaction_id`, and `level=ERROR` remain intact). Roll out via canary ring (`ledger-staging` -> 1% of prod nodes -> regional waves), running new regex rules in **shadow/match-counter mode** first to verify match rates before enabling redaction, and emit explicit `logs_dropped_rate_limit` metrics per service so any misconfigured quota alerts immediately.

2. **Blast radius:** An engineer runs a broad regex query (`{region="us-east"} |= "timeout"`) over 30 days of logs during an incident, scanning 50 TB of compressed chunks. How do you prevent one bad query from taking down the query tier for everyone else?
   - *Strong answer:* Enforce query guardrails in the Query Frontend: require at least one selective label (such as `service` or `cluster`) for ranges >6 hours, split queries into small time shards with per-tenant fair-queueing and concurrency caps, cap max bytes scanned per query (and per tenant per minute), isolate ad-hoc >24h queries onto a separate low-priority querier pool from <24h incident queries, and kill/cancel queries exceeding timeout or memory budgets cleanly.

3. **Rollback:** A new ingester release introduces a JSON parsing bug that mis-tags `level=ERROR` logs as `level=UNKNOWN` (breaking error dashboards and log-based alerts). How do you detect it, roll back, and recover the mis-tagged window?
   - *Strong answer:* Alert on sudden drops in `level=ERROR` / `level=INFO` ratios or spikes in `level=UNKNOWN` per service. Roll back the stateless ingester deployment immediately (new logs recover within seconds). Because raw log lines are preserved intact inside Kafka (e.g., 24h retention) and in object-storage chunks, replay the affected time window from Kafka (or run a targeted re-index/re-compaction job over the affected 2-hour chunks) to restore accurate `level` labels for the gap window.

4. **Archive storage tier math:** Your CFO asks to move the 7-year audit archive to Glacier Deep Archive ($0.00099/GB/mo) instead of Glacier Instant Retrieval ($0.004/GB/mo). Does that work with the 2-hour regulator SLA?
   - *Strong answer:* No -- Glacier Deep Archive standard restore takes 12 hours (even bulk is 48 hours, with no expedited option), which violates a 2-hour turnaround. Present the exact trade-off: for 730 TB over 7 years, Glacier Instant Retrieval costs ~$2,900/month (still tiny compared to the $180k/month baseline) and guarantees millisecond access; alternatively, keep years 1 to 2 in Instant Retrieval and years 3 to 7 in Flexible Archive with Expedited retrieval (1 to 5 minutes) if regulators accept a small per-GB restore fee.

5. **Schema drift vs structured queries:** Product teams keep changing nested JSON field types (for example, `amount` changes from integer to string in `phoenix-checkout`). How does your storage format avoid breaking ingestion while keeping queries fast?
   - *Strong answer:* Never enforce strict schema validation on the hot write path. Extract only a small, fixed set of core envelope fields (`timestamp`, `region`, `cluster`, `service`, `level`, `trace_id`, `transaction_id`) as typed/indexed columns, and store the full raw JSON payload as a compressed string/variant column (or Loki raw log line) parsed on read. When a team changes `amount`, ingestion never fails and engineers can still query it via JSON extraction at query time.

### Prove It

Build and test the core logging and correlation mechanics from this design in the matching `dayzero` labs:
- **Lab 7 (`labs/slo-and-alerts`):** Configure structured logging, Loki with bounded memory, and signal correlation (`make start LAB=slo-and-alerts`).
- **Lab 20 (`labs/one-request-many-signals`):** Build OpenTelemetry SDK and Collector pipelines correlating logs, traces, and metrics end-to-end (`make start LAB=one-request-many-signals`).
<!-- /dayzero:scoring -->