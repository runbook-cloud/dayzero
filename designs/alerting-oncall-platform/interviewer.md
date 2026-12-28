# Interviewer Guide: An Alerting and On-Call Platform

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-traffic | aliases: scale, traffic, volume, alerts, events, pages, storm, rate, teams, how many
Ledger has 180 on-call teams (~1,500 engineers) receiving alerts from Prometheus/Mimir rulers, log alerts, synthetic probes, cloud health events, and security SIEMs across 6 regions. Steady-state alert event volume is ~150 alert state transitions/sec (~13 million/day), resulting in ~300 actual human pages/day after deduplication and grouping. During a major regional outage or network flap, incoming alert events spike 1,000x to **150,000 alert events/sec** for 10 to 30 minutes.

### topic: latency-and-slo | aliases: latency, slo, sla, availability, uptime, delivery, speed, notification, paging
Platform availability SLO is **99.99%** (higher than any single product service -- the alerting platform MUST stay up when Ledger's main infrastructure is on fire!). End-to-end delivery latency for Sev-1/P1 alerts (from alert ingestion to push notification, SMS, or phone call initiated) must be **p95 <= 10 seconds and p99 <= 30 seconds**, even during a 150,000 events/sec alert storm.

### topic: independence-and-failure-domains | aliases: independence, isolation, region, cloud, outage, meta monitoring, self hosting, dependency, multi-region
Critical architectural rule: **never run the alerting and on-call platform on the same Kubernetes clusters, VPCs, or single cloud region that it monitors!** If `us-east` (where `phoenix-payments` runs) goes completely dark, the alerting platform must still receive external synthetic/regional alerts and page on-call engineers. It must run across independent failure domains (ideally multi-region or multi-cloud) with zero runtime dependency on Ledger's internal corporate SSO/VPN to acknowledge a page.

### topic: deduplication-grouping-and-inhibition | aliases: dedupe, deduplication, grouping, inhibition, silence, noise, storm, correlation, suppression
To stop alert fatigue and storms:
1. **Deduplication:** Identical firing alerts (same `dedupe_key` / fingerprint) across HA Prometheus/Ruler pairs must collapse into one incident.
2. **Grouping:** Related alerts (for example, 400 pods crashing in `cluster-us-east-12` or 50 services failing behind one down Postgres primary) must group into a single notification with a configurable short `group_wait` (e.g., 15-30s, or 0s for P0/P1) and `group_interval`.
3. **Inhibition & Silences:** A firing `ClusterDown` or `RegionNetworkDown` alert must inhibit hundreds of downstream pod/service alerts; planned maintenance windows must support time-bounded, auditable silences.

### topic: schedules-and-escalations | aliases: schedules, rotations, escalation, oncall, timezone, dst, overrides, ack, timeout, policy
Teams configure follow-the-sun rotations (Americas, Europe, APAC) with timezone/DST support, temporary shift overrides, and multi-level escalation policies (Primary -> Secondary after 5 minutes if unacknowledged -> Manager after 15 minutes). Escalation timers must be **durable and fault-tolerant** so a worker crash never drops an unacknowledged P1 escalation.

### topic: notification-channels-and-fallback | aliases: channels, sms, phone, voice, push, slack, email, providers, fallback, twilio, delivery
Supported channels: mobile push (APNs/FCM), SMS, automated voice call, Slack/chat, and webhook/Jira. External SMS/voice providers (e.g., Twilio, Vonage, AWS SNS) have per-account rate limits (e.g., 50-100 SMS/sec) and occasionally suffer carrier/regional outages. P1 pages must automatically **fail over across at least two independent SMS/voice/push providers** and prioritize P1 pages ahead of P3/P4 notifications in dedicated queues.

### topic: heartbeats-and-dead-mans-switch | aliases: heartbeat, watchdog, dead man, silent failure, blindness, health, missing, meta
A silent monitoring outage is worse than a noisy one. Every regional Prometheus/Ruler and synthetic prober sends a continuous heartbeat (`Watchdog` alert) every 60 seconds. If a heartbeat stops arriving for 3 minutes, the alerting platform itself must fire a P1 `MonitoringPipelineBlind` page to the observability on-call.

### topic: triage-and-runbooks | aliases: triage, runbook, context, enrichment, ai, wren-triage, automation, links
Every page must include structured context: affected service, SLO burn rate, runbook URL, recent deploy SHA, and dashboard link. Teams also want safe integration with `wren-triage` to attach read-only diagnostic snapshots (recent pod events, top error logs) to the incident thread without delaying the initial page!

### topic: security-and-audit | aliases: security, auth, webhook, abuse, spoofing, audit, compliance, postmortem, timeline
Inbound alert webhooks use scoped per-source API tokens and rate limits so a misconfigured script cannot spoof P1 pages for another team. Every incident lifecycle event (fired, grouped, notified, provider delivery receipt, acknowledged, escalated, resolved) is recorded in an immutable audit timeline (retained 2 years) for postmortems and MTTA/MTTR reporting.

### topic: team-and-operations | aliases: team, operations, cost, maintenance, deploy, upgrades
A 6-engineer reliability-tooling team operates the alerting platform. Deployments must be zero-downtime with continuous synthetic end-to-end "canary page" tests verifying that a test alert traverses ingestion -> grouping -> escalation -> delivery receipt every 5 minutes.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

A major cloud networking outage hits `us-east` at 02:00 UTC, triggering three simultaneous crises on your alerting platform:
1. **150,000 events/sec alert storm:** 400 clusters and 1,200 services fire cascading alerts at 1,000x normal rate, including a buggy alert rule from an analytics team firing 120,000 P3 alerts/sec with a unique `timestamp` label in every alert (defeating naive exact-fingerprint deduplication!).
2. **Primary SMS/voice provider outage:** Your primary SMS/voice provider (Twilio) returns HTTP 503 for 20% of US numbers and hits rate limits, while 15 genuine P1 `phoenix-payments` and `phoenix-checkout` pages must reach sleeping engineers within 30 seconds.
3. **Heartbeat silence:** `us-east` Prometheus Rulers stop sending `Watchdog` heartbeats because the region is partitioned.

Adapt your design for the remaining 25 minutes:
- How do you stop the **120,000/sec unique-label P3 alert storm** from OOMing your ingestion/dedupe tier or delaying the 15 genuine P1 `phoenix-payments` pages past 30 seconds?
- How do you guarantee sleeping engineers still get woken up within 30 seconds when Twilio is failing 20% of calls and rate-limiting?
- How do you surface the `us-east` `Watchdog` heartbeat failure cleanly without spamming 180 teams with false pages?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes a single Alertmanager pod inside `us-east` calling Twilio synchronously without clarifying failure-domain independence, 1,000x storm load, durable escalations, provider failover, or dead-man's-switch heartbeats.
- **Acceptable:** Clarifies alert volume, 99.99% availability, deduplication/grouping, on-call schedules/escalations, and multi-channel notifications before designing.
- **Senior:** Immediately nails the cardinal rule of alerting architecture (**strict failure-domain independence from the monitored infrastructure**), separates P1 urgent paging from P3/P4 noise, identifies unique-label dedupe attacks, and designs for durable escalation timers + multi-provider fallback + continuous heartbeat monitoring.

### Area 2: Numbers
- **Weak:** Sizes the platform for 150 events/sec steady state and completely misses the 150,000 events/sec storm or SMS provider rate limits.
- **Acceptable:** Computes 150/sec avg vs 150,000/sec storm (~1000x), ~300 pages/day normal, and notes Twilio's 50-100 SMS/sec cap requires strict grouping and priority queuing.
- **Senior:** Connects storm math directly to backpressure and memory limits:
  - **Unique-label storm math (minute 20):** 120,000 unique alerts/sec x ~1 KB = **120 MB/sec** (~7.2 GB/minute of unique fingerprints!). An unbounded in-memory dedupe map or single Postgres table crashes in <60 seconds -> requires **per-source ingestion quotas + cardinality/fingerprint caps + priority-lane isolation (P0/P1 vs P3/P4)**!
  - **Delivery budget (<30s):** Ingest + classify (<1s) + P1 fast-lane dedupe/group (0-5s) + schedule resolution (<0.5s) + parallel push + SMS/voice dispatch with 5-8s provider timeout + automatic fallback to Provider B = **~10 to 20 seconds** even when Provider A returns 503!

### Area 3: Design
- **Weak:** Single-region monolithic Alertmanager + Postgres polling loop + synchronous HTTP calls to one SMS provider, hosted inside Ledger's main `us-east` cluster.
- **Acceptable:** Multi-region/independent deployment with ingestion API, Kafka/durable queue, grouping/dedupe/inhibition engine, durable schedule/escalation store, and notification workers supporting push/SMS/voice/Slack.
- **Senior:** Designs a **storm-proof, failure-domain-independent alerting pipeline**:
  - **Independent Multi-Region Active-Active Hosting:** Deployed outside Ledger's primary `us-east` production VPC/clusters (e.g., independent multi-region/multi-cloud active-active clusters with independent DNS and mobile-app direct auth so engineers can ack pages even if Ledger SSO/VPN is down).
  - **Priority-Split Ingestion & Storm Shield:** Stateless edge ingest classifies incoming alerts by `severity` + verified `source_token` into **physically separate queues/partitions: P0/P1 Critical Lane vs P2/P3/P4 Standard Lane**, enforcing per-source rate limits and **per-rule cardinality caps** (auto-collapsing or tripping a circuit breaker on any single rule generating >100 unique fingerprints/minute into one meta-alert: `AlertRuleStormDetected`!).
  - **Stateful Grouping, Inhibition & Incident State Machine:** Partitioned by `(team_id, group_key)` (backed by strongly consistent replicated store) handling dedupe, inhibition rules (`RegionDown` suppresses child alerts), active silences, and **durable escalation timers** (surviving worker crashes, using idempotent `notification_id`s).
  - **Multi-Provider Delivery Engine:** Dedicated P1 notification workers dispatching **parallel or fast-cascading channels** (mobile push with critical-alert bypass + SMS/voice via Provider A with automatic failover to Provider B on HTTP 5xx, timeout, or missing delivery receipt within 10s).
  - **Async Enrichment:** Attach `wren-triage` diagnostic snapshots asynchronously AFTER the initial page is dispatched so slow enrichment never delays waking the engineer!

### Area 4: Failure and Recovery
- **Weak:** Lets the 120k/sec P3 storm share queues/DB with P1 `phoenix-payments` alerts, retries Twilio blindly until 30s passes, or pages all 180 teams when `us-east` Watchdog stops.
- **Acceptable:** Rate-limits the analytics P3 source, fails over from Twilio to Vonage/SNS, and alerts the observability team on missing Watchdog heartbeats.
- **Senior:** Solves all three minute-20 crises cleanly:
  - **120k/sec unique-label P3 storm:** (1) Per-source/per-rule rate limiter + **fingerprint cardinality circuit breaker** detects the analytics rule producing >100 unique fingerprints/min within seconds, trips that single rule into **storm-collapsed mode** (emitting 1 grouped warning to the analytics team and dropping/sampling the remaining 119,999/sec at the ingest edge); (2) because P0/P1 traffic flows through a **physically isolated queue, DB pool, and worker fleet**, the 15 genuine `phoenix-payments` / `phoenix-checkout` P1 pages experience zero queue delay (<5s)!
  - **Twilio 503 + rate limits:** P1 notification workers send **high-priority mobile push (critical alert sound)** AND voice/SMS simultaneously (or cascade within 5s); when Twilio returns 503/429 or times out in 5s, a per-provider health circuit breaker immediately routes to **Provider B (Vonage/AWS SNS)**; separate P1 vs P3 provider rate-limit pools ensure P3 notifications never consume P1 SMS quota.
  - **`us-east` Watchdog silence:** The independent heartbeat monitor detects `us-east` Ruler silence after 3 minutes and fires ONE P1 `RegionMonitoringBlind(us-east)` alert routed to the **Observability / Infrastructure IC** (NOT 180 individual product teams!), while external multi-region synthetic probes continue directly firing P1 pages for customer-facing `phoenix-payments` outages!

### Area 5: Trade-Offs and Communication
- **Weak:** Treats all alerts equally or tries to make `wren-triage` enrichment synchronous before paging.
- **Acceptable:** Explains grouping delay (`group_wait`) vs paging speed, push vs SMS/voice reliability, and self-hosting vs independent hosting.
- **Senior:** Explicitly weighs key trade-offs: **zero `group_wait` on P0/P1** (immediate wake-up, risk of 1 extra follow-up update) vs **30s `group_wait` on P2/P3** (clean grouping, less noise); **async enrichment** (never block a P1 page waiting for `wren-triage` or log queries); **active-active multi-region ingest with idempotent `dedupe_key`** (guarantees high availability, accepts tiny risk of duplicate push on rare split-brain which is far better than a missed P1 page!).

### What Separates a Senior Answer from an Acceptable One
- **Failure-domain independence (including auth/ack!):** Acceptable answers put alerting in another AZ. Senior answers host it outside the monitored region/VPC AND ensure engineers can acknowledge pages without needing Ledger's internal VPN or corporate SSO (which might be down during the outage!).
- **Per-rule cardinality circuit breaker:** Senior answers specifically defeat the unique-label (`timestamp` in label) storm by capping unique fingerprints per rule/source and collapsing offending rules into a single storm meta-alert at the edge.
- **Physically isolated P0/P1 fast lane:** Senior answers never let 120,000 P3 events/sec share Kafka partitions, DB write pools, or SMS provider rate limits with 15 genuine P1 pages.
- **Multi-provider delivery with receipt verification:** Senior answers know HTTP 200 from an SMS API does not guarantee carrier delivery, so they combine mobile critical push + multi-provider SMS/voice failover + durable escalation timers.
- **External synthetic probes + Watchdog separation:** Senior answers pair regional Watchdog heartbeats (pages observability IC) with external multi-region synthetic probes (still pages `phoenix-payments` even if `us-east` Prometheus is completely dead!).

### Five Hard Follow-Up Questions

1. **Change control:** A team wants to update routing rules, inhibition policies, and on-call escalation schedules. A single typo in an inhibition regex once silenced all P1 database alerts for 4 hours. How do you make routing and schedule changes safe?
   - *Strong answer:* Store routing/inhibition rules as versioned config in Git with automated CI validation: schema checks, **unit test fixtures** (asserting that golden P1 `phoenix-payments` alerts STILL route to the right escalation policy and are NEVER matched by new inhibition/silence rules), and a dry-run diff preview before applying. Roll out platform rule-engine code changes via canary region with continuous 5-minute synthetic canary pages verifying end-to-end delivery.

2. **Blast radius:** An engineer creates a broad silence (`region=~".*"`) during maintenance, accidentally silencing P1 alerts for all 180 teams. How do you bound silence blast radius?
   - *Strong answer:* Scope silences strictly by **tenant/team RBAC** (Team A can only silence alerts carrying `team="team-a"`), reject wildcard-all matchers without explicit Platform-Admin role + two-person approval, enforce maximum silence durations (e.g., 24 hours max), and never allow silences to suppress `Watchdog` / meta-monitoring alerts.

3. **Rollback:** A new release of the grouping/dedupe service has a memory leak or bug that drops escalation timers. How do you detect it within minutes and roll back cleanly without losing active unacknowledged incidents?
   - *Strong answer:* Continuous 5-minute end-to-end **synthetic canary page** (firing a test alert, verifying delivery receipt and escalation timer firing against a test webhook) catches broken delivery or dropped timers within 5 minutes. Because incident state and escalation timers live in a durable replicated store (not only in worker RAM), roll back the stateless workers to the previous immutable release; workers reload all open unacknowledged incidents and fire overdue escalations immediately.

4. **Timezone and DST bugs in follow-the-sun rotations:** During US/Europe Daylight Saving Time transitions (which occur on different weekends!), naive schedule math leaves a 1-hour gap with **zero on-call engineers** assigned to `phoenix-payments`. How do you prevent gaps?
   - *Strong answer:* Store rotation handoffs in each shift's IANA timezone and materialize upcoming 30-day concrete UTC shift intervals in advance, running a **coverage invariant validator** on every schedule edit and daily cron that verifies 100% continuous coverage with zero gaps (alerting the team manager days ahead if any future gap or orphan escalation exists, and always defining a fallback escalation target).

5. **Preventing self-DDoS on ack/incident dashboards:** During a huge outage, 1,500 engineers open the incident web UI and mobile app simultaneously to check status while the alerting platform is already under storm load. How do you keep paging unaffected?
   - *Strong answer:* Strictly isolate the **read-heavy UI/API tier** (backed by read replicas and cached incident summaries) from the **write/dispatch paging pipeline**, so UI refresh storms never contend with P1 alert ingestion, escalation timers, or notification dispatch.

### Prove It

Build and test the core alerting, burn-rate, and triage mechanics from this design in the matching `dayzero` labs:
- **Lab 7 (`labs/slo-and-alerts`):** Instrument multi-window SLO burn-rate alerts, grouping, and inhibition (`make start LAB=slo-and-alerts`).
- **Lab 13 (`labs/triage-assistant`):** Build `wren-triage`, a guarded incident triage CLI with read-only diagnostic gathering and approval gates (`make start LAB=triage-assistant`).
- **Lab 19 (`labs/metrics-that-answer-questions`):** Configure Prometheus alerting rules and production PromQL queries (`make start LAB=metrics-that-answer-questions`).
<!-- /dayzero:scoring -->