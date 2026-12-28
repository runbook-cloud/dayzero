# Interviewer Guide: Safe Configuration and Feature-Flag Delivery

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-clients | aliases: scale, traffic, clients, pods, sdk, evaluations, volume, flags, config, how many
Ledger runs ~100,000 backend `phoenix-*` service pods across 6 regions plus ~5 million concurrent web and mobile app clients. Services evaluate flags **~20 million times per second** globally (every incoming request evaluates 10 to 50 flags). There are ~4,000 active feature flags and ~1,500 structured dynamic configuration documents (ranging from 1 KB to 200 KB each; total active rule payload per service is typically 50 KB to 500 KB, ~50 MB globally). Teams make ~600 config/flag changes per day.

### topic: evaluation-latency-and-locality | aliases: latency, slo, sla, local, in-memory, evaluation, speed, performance, network, rpc
Flag evaluation on the hot request path inside `phoenix-*` MUST happen **in-memory locally in under 100 microseconds** (zero network RPC per evaluation!). Calling a central flag server on every request would add latency and create a catastrophic global SPOF. SDKs hold an in-memory snapshot of their service's rules and evaluate targeting rules locally (deterministic hashing on `user_id` / `merchant_id` / `region`).

### topic: propagation-and-kill-switch | aliases: propagation, kill switch, rollback, speed, streaming, sse, polling, latency, delivery
Two distinct delivery speeds are required:
1. **Normal config and flag rollouts:** Progressive staged delivery (canary -> 1% -> 10% -> 50% -> 100% across regions/cells) over minutes to hours, gated by automated SLO/error-rate checks.
2. **Emergency kill-switch / rollback:** Flipping a kill-switch or reverting a bad config MUST propagate globally to 99.9% of backend pods within **5 seconds** (and web/mobile clients within 30 seconds).

### topic: availability-and-control-plane-outage | aliases: availability, outage, resilience, fallback, cache, startup, boot, control plane, cold start
Control-plane availability SLO is 99.99%. Hard resilience rule: if the central config/flag control plane goes completely offline for **2 hours**, all 100,000 running pods MUST keep evaluating their last-known-good snapshot with zero errors, AND newly autoscaled pods starting during the outage must still be able to boot cleanly from a local/regional cached snapshot (e.g., regional relay proxy / object-storage CDN snapshot + compiled-in safe defaults).

### topic: validation-and-schema-safety | aliases: validation, schema, types, json, bounds, safety, static, errors, syntax, config
Past outages were caused by setting a timeout to `0`, a percentage to `150`, or a string where an integer was expected. Every dynamic config document must have a strict versioned schema (JSON Schema / Protobuf / CUE) enforcing types, min/max bounds, and cross-field invariants validated both at edit time (before saving) AND in the SDK before atomically swapping the active in-memory snapshot (invalid payloads are rejected while keeping the last-known-good snapshot active).

### topic: targeting-and-consistency | aliases: targeting, percentage, bucketing, hash, sticky, experiment, consistency, salt, user, segmentation
Flags support deterministic percentage rollouts (`hash(flag_salt + user_id) % 10000 < pct`), attribute targeting (`region`, `merchant_tier`, `app_version`), and explicit allowlists/denylists. A user in the 10% bucket must remain in the bucket when the rollout increases to 25% (monotonic bucketing), and different flags must use independent salts so the same 10% of users do not get hit by every risky experiment simultaneously.

### topic: blast-radius-and-auto-halt | aliases: blast radius, canary, waves, auto halt, metrics, telemetry, rollback, regression, slo
High-risk configs (payment routing weights, fraud thresholds, checkout flags) must NEVER jump straight from 0% to 100% globally. Delivery integrates with regional metrics (Prometheus/SLO burn rate): if error rate or p99 latency degrades on the newly flagged cohort (or canary region) relative to baseline, the rollout halts and auto-reverts to the previous immutable config version within 60 seconds.

### topic: security-and-approvals | aliases: security, auth, rbac, approvals, compliance, audit, pci, soc2, secrets, client
Dynamic config is NOT a secret store (secrets must never live in feature flags; automated scanners block secret patterns). Mobile/web clients must NEVER receive internal targeting rules, private merchant allowlists, or unreleased internal flag names -- edge/relay evaluators evaluate or filter client-safe flag sets only. Production changes to Tier-0 services (`phoenix-payments`, `phoenix-checkout`, `phoenix-ledger`) require peer review (separation of duties) and immutable 7-year audit logs (who, what diff, why, when, exact version), while emergency kill-switches allow single-operator immediate revert with post-hoc audit alert.

### topic: flag-hygiene-and-lifecycle | aliases: hygiene, stale, debt, cleanup, lifecycle, size, bloat, expiry
Unchecked feature flags accumulate forever, bloating SDK payloads and leaving dead code paths. Every temporary release flag requires an owner and an expiration date (default 30 to 90 days) with automated stale-flag alerts when a flag stays at 100% or 0% unchanged for >30 days.

### topic: team-and-operations | aliases: team, operations, architecture, relay, edge, cdn, cost
A 6-engineer platform team operates the config/flag service. Streaming updates to 100,000 pods and 5 million mobile/web clients directly from one central database would melt the control plane; a hierarchical fan-out layer (regional relay proxies / edge CDN) is expected.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

A senior product manager pushes a dynamic config change to `phoenix-checkout` adjusting payment-retry timeouts and enabling a new fraud-scoring flag:
1. **Latent semantic bug + instant blast:** The JSON passes basic type validation (timeout is a valid integer `50` ms, well below the 150 ms p50 of `phoenix-payments`!), AND an engineer accidentally triggers a global push while the **central config control-plane database fails over** (10-second control-plane glitch).
2. **Thundering-herd reconnect + mobile client leak:** When the central control plane briefly blips, **100,000 backend pods** and **2 million mobile clients** attempt to reconnect and re-download their full config bundles at once, AND security notices a new flag rule accidentally lists 500 enterprise merchant IDs in a flag targeted to mobile clients.

Adapt your design for the remaining 25 minutes:
- How does your platform catch or contain a **semantically broken but syntactically valid** config (`timeout: 50ms`) before it takes down `phoenix-checkout` globally, and how fast does the kill-switch revert it?
- How do you survive **100,000 pods + 2M mobile clients reconnecting simultaneously** during a control-plane blip without melting the control plane or breaking running/autoscaling pods?
- How do you guarantee that **internal targeting rules and 500 enterprise merchant IDs** can NEVER leak to mobile/web clients?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes calling a central REST/Redis service on every flag check or storing flags in Kubernetes ConfigMaps requiring pod restarts, without clarifying 20M evals/sec, <100us local evaluation, 5s kill-switch, schema bounds, or client-side data isolation.
- **Acceptable:** Clarifies local in-memory SDK evaluation, streaming/SSE updates, progressive rollouts, schema validation, and last-known-good fallback.
- **Senior:** Quickly pins down the core architecture drivers: 20M evals/sec (local in-memory SDK is mandatory), hierarchical fan-out for 100k pods + 5M mobile clients, strict separation of **backend rules vs client-safe evaluated values**, semantic vs syntactic safety (progressive waves + metric-gated auto-rollback), and 2-hour control-plane outage survival including **cold-starting autoscaled pods**.

### Area 2: Numbers
- **Weak:** Ignores fan-out bandwidth, reconnect storm math, or memory footprint of in-memory SDK snapshots.
- **Acceptable:** Computes 20M evals/sec globally (~200 evals/sec/pod -> trivial in-memory), ~50-500 KB per-service snapshot (tiny in RAM), and notes 100k pods + 2M mobile clients cannot connect directly to one central DB.
- **Senior:** Connects numbers directly to the fan-out and reconnect-storm design:
  - **Reconnect storm math (minute 20):** 100,000 pods x 250 KB full bundle = **25 GB**; 2M mobile clients x 20 KB = **40 GB** -> **65 GB sudden egress + 2.1M simultaneous TLS/stream handshakes** if everyone reconnects directly to the central control plane!
  - **Hierarchical fan-out + delta math:** Central Control Plane -> Regional Relay Proxies (e.g., 6 regions x 5-10 stateless relays = ~50 connections to central!) -> Edge CDN / Regional Relays -> pods/clients. Using **ETag / version-checked delta updates** (typical kill-switch diff is <1 KB!) + **exponential backoff with jitter** means a 10s central DB failover causes **zero pod disconnects** (relays stay connected to pods and serve cached version `V` until central recovers!).

### Area 3: Design
- **Weak:** Direct DB/API polling from 100k pods and 5M mobile clients, raw untyped JSON edits, and global 0%-to-100% pushes.
- **Acceptable:** Uses an authoritative control plane (Git/DB + schema validator + approval workflow), immutable versioned config snapshots published to object storage/CDN, regional relay proxies streaming updates (SSE/gRPC) to in-memory SDKs, and metric-based canary rollback.
- **Senior:** Designs a **4-tier, zero-SPOF, blast-radius-bounded delivery system**:
  - **Authoring & Validation Control Plane:** Immutable versioned config bundles (`v1234`), strict schema + **semantic range/invariant validators** (e.g., `checkout_timeout_ms >= 200` and `< upstream_timeout_ms`), peer-review approval for Tier-0 services, and 7-year audit log.
  - **Hierarchical Fan-Out (Decoupled Data Plane):** Control plane publishes signed immutable snapshots + compact **deltas** to regional object storage / CDN AND pushes notifications to **Regional Relay Proxies** (e.g., LaunchDarkly-relay / OpenFeature / Envoy-xDS style).
    - Backend `phoenix-*` pods hold persistent gRPC/SSE streams to their **local-region Relay Proxy** (never the central DB!), receiving kill-switch deltas in **<2 seconds** and atomically swapping immutable in-memory structs (lock-free atomic pointer swap).
    - **Cold-start survival:** Newly autoscaled pods fetch their last-known-good snapshot from the regional Relay Proxy or regional object-storage CDN mirror (never blocked on central control plane!), falling back to compiled-in safe defaults if all else fails.
  - **Client-Safe Edge Evaluation (Mobile/Web):** Mobile and web clients NEVER download raw targeting rule files! Instead, an **Edge Evaluator** (at `wren-proxy` / regional edge) evaluates rules for the authenticated user context and returns ONLY the tiny resolved boolean/value map (`{"new_checkout_ui": true}`) -- completely impossible to leak private merchant IDs or unreleased flags!
  - **Progressive Rollout & Auto-Halt (`wren-rollout`):** Every config version rolls out via rings (`ledger-staging` -> 1% canary pods/region -> 10% -> 50% -> 100%) with automated regional SLO/error-rate gates comparing flagged vs control cohorts and triggering an instant revert to `v(N-1)` on regression.

### Area 4: Failure and Recovery
- **Weak:** Relies solely on JSON type checking (missing the `timeout: 50ms` semantic bug!), lets 100k pods hammer the central control plane on failover, or ships raw targeting rules to mobile SDKs.
- **Acceptable:** Uses canary rollout + metric rollback to catch `50ms`, puts regional relays in front of the control plane, and filters mobile flags on the server.
- **Senior:** Solves all three minute-20 crises cleanly:
  - **Semantically broken `timeout: 50ms`:** Two defenses: (1) **Semantic schema bounds** (cross-field / domain min-max constraints in CUE/JSON Schema, e.g., `min: 200ms`, should reject `50ms` at authoring time); (2) even if a bad semantic value passes bounds (e.g., `250ms` during a latency spike), **enforced progressive rollout rings** (never allowing a direct global 100% push on Tier-0 `phoenix-checkout` without explicit break-glass!) isolate the bug to `ledger-staging` or 1% canary in 1 region -> automated SLO burn-rate gate detects timeout spike within 30 to 60 seconds and **auto-reverts** the config pointer to `v(N-1)` -> kill-switch delta reaches 99.9% of pods via regional relays in **<5 seconds**!
  - **100k pods + 2M mobile reconnect storm:** Because backend pods connect to **Regional Relay Proxies** (not the central DB) and mobile clients poll/stream through **CDN/Edge Evaluators**, a 10-second central DB failover does NOT drop pod or mobile connections at all! Even if a regional relay restarts, pods use **jittered reconnect + ETag/version conditional sync** (sending `If-None-Match: v1234` -> HTTP 304 / zero payload if unchanged!), keeping running pods 100% unaffected and cold-start pods booting from regional object-storage snapshots.
  - **Preventing enterprise merchant ID leak to mobile:** Enforce **strict namespace/visibility separation** (`server-only` vs `client-safe` flag schemas; server-only flags are never serialized into client bundles) AND perform **server/edge-side rule evaluation** for mobile/web clients so raw targeting predicates (`merchant_id in [...]`) never leave Ledger's servers!

### Area 5: Trade-Offs and Communication
- **Weak:** Confuses server-side SDKs (trusted, evaluate locally) with untrusted mobile/web clients (must not see raw rules), or ignores why ConfigMaps fail at 5s kill-switch latency.
- **Acceptable:** Explains push/streaming vs polling, local vs remote evaluation, and why dynamic config is safer than code deploys only when gated like code.
- **Senior:** Explicitly articulates the core principle: **"Config changes ARE production deployments"** -- they require the same schema validation, peer review, canary waves, metric gates, and instant rollback as binary releases. Weighs push/SSE streaming (sub-5s kill-switch, stateful relay connections) vs CDN polling (trivial scale for 5M mobile clients, 30s convergence), and explains why immutable snapshot + delta pointer flips make rollback O(1) and deterministic.

### What Separates a Senior Answer from an Acceptable One
- **Treating config as code with progressive delivery + metric auto-revert:** Acceptable answers validate JSON syntax. Senior answers know syntactically valid values (`timeout: 50ms`) still take down production and enforce **canary rings + automated cohort SLO rollback** before global promotion.
- **Zero-leak client evaluation boundary:** Senior answers never ship raw targeting rules or allowlists to mobile/web clients; they evaluate flags at the edge/backend and send only resolved values for that user.
- **Hierarchical fan-out insulating pods from central DB blips:** Senior answers place Regional Relay Proxies + CDN/object-storage snapshots between the control plane and 100k pods so a central DB failover causes **zero** pod reconnect storms and never blocks pod autoscaling.
- **Atomic lock-free SDK swap + SDK-side validation:** Senior answers validate snapshots inside the SDK too (defense in depth) and swap an immutable in-memory snapshot pointer atomically so concurrent request threads never see half-updated config.
- **Deterministic salted bucketing:** Senior answers use `hash(flag_salt + entity_id)` so rollouts are monotonic (10% is a subset of 25%) and independent across flags.

### Five Hard Follow-Up Questions

1. **Change control:** A product team wants to change a critical `phoenix-payments` routing config immediately during an incident (e.g., shifting 100% traffic away from a failing card processor) without waiting 30 minutes for a slow canary wave. How do you support fast emergency overrides without opening a loophole for reckless normal pushes?
   - *Strong answer:* Separate **forward feature/config rollouts** (mandatory peer review + progressive canary rings) from **explicit kill-switches / pre-tested fallback modes** (single-operator immediate execution with automatic P1 audit alert to the team channel). Keep emergency failover routes pre-validated in schema and exercised in staging so flipping the switch is a safe, bounded, auditable 5-second operation.

2. **Blast radius:** A corrupt config bundle somehow slips past control-plane validation and is published to object storage. If all 100,000 pods crash-loop trying to parse it, you have a global outage. How do you prevent a poison-pill config bundle from crashing pods?
   - *Strong answer:* Every SDK verifies the bundle's **cryptographic signature + schema/JSON parse + semantic bounds** into a staged struct BEFORE swapping the active atomic pointer. If validation or parsing fails, the SDK rejects the corrupt bundle, increments a high-priority `config_validation_failed` metric (triggering an immediate alert and halting rollout), and **keeps serving the last-known-good snapshot** (or compiled-in defaults on cold boot) -- never panicking or crashing the process.

3. **Rollback:** You rolled out Flag A (`v100 -> v101`), then 5 minutes later another team rolled out Flag B (`v101 -> v102`). Now Flag A is causing a checkout regression. How do you roll back Flag A without accidentally reverting Flag B?
   - *Strong answer:* Store and version flags **per-flag / per-service** as independent logical revisions compiled into each service's immutable snapshot. Reverting Flag A generates a new monotonic snapshot `v103` that restores Flag A to its `v100` state while preserving Flag B's `v102` state (never blindly rolling back a global monolith blob across unrelated teams!).

4. **Observability and attribution (which flag broke checkout?):** With 600 flag changes/day across 4,000 flags, `phoenix-checkout` 5xx errors jump at 14:22 UTC. How do engineers immediately pinpoint WHICH flag caused it?
   - *Strong answer:* Record **flag evaluation exposures** (emitting lightweight sampled exposure events or attaching active changed-flag IDs / snapshot version to OpenTelemetry trace spans and structured error logs) AND overlay every config/flag change timestamp as an annotation on Grafana SLO dashboards. Automated cohort analysis compares error rate of `flag_X=true` vs `flag_X=false` to highlight the culprit in under 60 seconds.

5. **Flag debt and combinatorial explosion:** A checkout handler accumulates 14 nested `if (flag)` branches over a year, creating untested flag combinations that break when an old flag is finally toggled. How do you prevent flag sprawl?
   - *Strong answer:* Enforce mandatory **flag types** (`temporary_release` with 30-90 day expiry vs `permanent_ops_killswitch`), automatically open cleanup PRs / Slack reminders when a temporary flag stays at 100% or 0% for 30 days, track `last_evaluated_at` telemetry to detect dead flags, and cap max active temporary flags per service in CI/lint checks.

### Prove It

Build and test the core progressive-delivery, GitOps reconciliation, and wave-rollout mechanics from this design in the matching `dayzero` labs:
- **Lab 8 (`labs/safe-canary`):** Run automated Canary and Blue-Green rollouts with metric analysis and automatic rollback (`make start LAB=safe-canary`).
- **Lab 22 (`labs/two-ways-to-reconcile`):** Compare declarative GitOps reconciliation across Argo CD and Flux (`make start LAB=two-ways-to-reconcile`).
- **Lab 6 (`labs/fleet-rollout`):** Build `wren-rollout` with staged waves, health gates, and automatic halt on failure (`make start LAB=fleet-rollout`).
<!-- /dayzero:scoring -->