# Interviewer Guide: Global Traffic Routing and an Edge Network

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: traffic-and-scale | aliases: scale, traffic, rps, qps, bandwidth, volume, connections, users, peak, how much
Ledger serves 250,000 HTTP/HTTPS requests per second globally at peak (80,000 RPS average), with ~4 million concurrent persistent TLS connections (HTTP/2 and HTTP/3/QUIC). Average request payload is 2 KB and average response is 12 KB (~3 GB/sec = ~24 Gbps steady egress at peak). Roughly 65% of traffic is dynamic API calls (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`), 25% is cacheable read endpoints (product catalog, exchange rates, public status), and 10% is static web assets.

### topic: geography-and-origins | aliases: regions, pops, edge, origins, sites, geography, locations, latency, topology, multi-region
Ledger operates 4 core origin regions (`us-east`, `us-west`, `eu-west`, `ap-south`) and plans to operate (or lease bare-metal/cloud capacity in) 18 edge Points of Presence (PoPs) near major internet exchanges across North America, Europe, and Asia-Pacific. Each core origin region runs active-active `phoenix-*` clusters with regional headroom of 1.5x its normal peak load (so a region can absorb spillover from one failed neighbor, but not all global traffic at once).

### topic: latency-and-availability-slo | aliases: slo, sla, latency, availability, uptime, failover, rto, speed, handshake, performance
Global edge availability SLO is 99.99% (4.3 minutes/month). Target TLS termination latency (TCP + TLS 1.3 handshake) is p95 <= 40 ms globally. Automatic failover away from an unhealthy PoP must complete in under 15 seconds; automatic failover away from a degraded origin region must complete in under 30 seconds without relying on slow client DNS TTL expiry.

### topic: routing-and-anycast | aliases: anycast, bgp, dns, geodns, routing, ecmp, failover, health check, traffic steering
Ledger owns a `/24` IPv4 block and `/48` IPv6 block and can announce Anycast BGP prefixes from edge PoPs (with ECMP inside each PoP to `wren-proxy` L4/L7 nodes), or combine GeoDNS with regional Anycast VIPs. Clients include mobile apps, browsers, and partner server-to-server webhooks; many enterprise ISP resolvers ignore DNS TTLs below 60 seconds and cache records for 5 to 15 minutes.

### topic: state-and-stickiness | aliases: state, stateful, sticky, sessions, affinity, residency, gdpr, region affinity, data
API requests are stateless at the HTTP layer (JWT/OAuth bearer tokens validated at the edge), EXCEPT:
1. EU customers' account and ledger writes (`eu-west`) must remain pinned to EU origins under normal operation (and may only fail over to a secondary EU site or return degraded read-only mode if EU is completely down, never silently write EU PII to `us-east`).
2. Long-lived WebSocket / gRPC streams (~200,000 concurrent) tolerate brief reconnects on PoP failover, provided clients reconnect with jitter.

### topic: security-ddos-and-waf | aliases: security, ddos, waf, rate limit, tls, certificates, mtls, bot, attack, flood
Past incidents included a 40 Gbps SYN/UDP volumetric flood and a 1.2 million RPS L7 HTTP credential-stuffing attack targeting `/v1/login` and `/v1/checkout`. The edge must terminate TLS 1.3 (with automated certificate rotation and zero downtime), drop L3/L4 floods before they hit L7 proxies, apply L7 rate limiting and WAF rules at the edge, and authenticate edge-to-origin traffic over mTLS so origins reject direct public-internet bypasses.

### topic: caching-and-invalidation | aliases: cache, caching, cdn, ttl, invalidation, purge, static, dynamic
25% of traffic (catalog, public FX rates) is cacheable for 30 to 300 seconds; 10% (static assets) is immutable and content-hashed (1-year TTL). Cache purge for non-immutable API responses must propagate globally to all 18 PoPs within 5 seconds. Never cache authenticated `phoenix-payments` or `phoenix-checkout` responses.

### topic: origin-protection-and-resilience | aliases: origin, circuit breaker, retry, timeout, overload, load shedding, backpressure, brownout
Origins (`phoenix-api`, `phoenix-payments`) degrade sharply if request concurrency exceeds 1.5x normal peak. `wren-proxy` at the edge must enforce per-origin connection pooling, request hedging/retries ONLY for idempotent GETs with strict retry budgets (max 10% retry ratio), circuit breakers, and priority load shedding (protect `phoenix-payments` over analytics/catalog reads during overload).

### topic: config-distribution-and-control-plane | aliases: config, control plane, deploy, propagation, routing table, canary, version
Edge routing rules, rate-limit thresholds, WAF rules, and TLS certificates are managed from a central control plane. A bad routing or WAF config pushed to all 18 PoPs simultaneously would cause a global outage; config updates must validate syntactically and semantically, roll out progressively (canary PoP -> regional waves), and auto-rollback within 60 seconds if edge 5xx or drop rates spike. Edge PoPs must continue serving traffic using last-known-good config if the central control plane goes down completely.

### topic: observability-and-team | aliases: observability, metrics, logs, telemetry, monitoring, team, oncall, synthetic
An 8-engineer edge/networking team operates the edge platform. Required signals include per-PoP BGP route state, L4/L7 drop rates, TLS handshake latency, edge-to-origin RTT and error rates, cache hit ratio, and synthetic probes from external ISPs every 10 seconds.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

During peak European and US East overlap, two failures strike together:
1. **Gray failure in `us-east` origin:** `us-east` does NOT go completely dark -- TCP health checks still pass, and `/healthz` returns 200 OK, but a database lock contention bug makes 35% of `phoenix-checkout` requests time out after 8 seconds while `phoenix-api` stays healthy.
2. **Simultaneous L7 flood + PoP transit cut:** A botnet launches a **2 million RPS** distributed L7 HTTP flood against `/v1/checkout` from 80,000 residential IPs across 12 PoPs, while one major Frankfurt edge PoP loses its upstream transit link and begins dropping 40% of packets (partial blackhole, BGP session still flapping).

Adapt your design for the remaining 25 minutes:
- How does your edge detect and drain `us-east`'s **gray failure** for `phoenix-checkout` within 30 seconds without falsely draining healthy `phoenix-api` traffic or cascading overload onto `us-west`?
- How do you stop the 2M RPS distributed L7 flood (80k IPs, so simple per-IP limits alone are weak) without blocking real checkout customers?
- How do you withdraw or dampen the flapping Frankfurt PoP cleanly without causing global TCP connection resets across healthy PoPs?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes putting CloudFront/Route53 in front of `us-east` without clarifying Anycast vs GeoDNS, TLS/mTLS, EU data residency, origin headroom, DDoS threat model, or sub-30s failover constraints.
- **Acceptable:** Clarifies peak RPS (250k), latency SLO, 4 origin regions, Anycast/DNS routing, caching, and basic DDoS/WAF protection.
- **Senior:** Systematically uncovers the hard constraints: ISP resolvers ignoring low DNS TTLs (requiring Anycast + edge-to-origin steering), EU write residency (cannot blindly fail over EU writes to US), 1.5x origin headroom (spillover math), control-plane independence, and L4 vs L7 attack profiles.

### Area 2: Numbers
- **Weak:** Ignores bandwidth, connection memory, or origin spillover capacity math.
- **Acceptable:** Computes peak bandwidth (~250k RPS x 14 KB = ~3.5 GB/sec = ~28 Gbps), 4M concurrent connections across 18 PoPs (~220k connections/PoP), and notes that 1.5x origin headroom limits how much traffic one region can absorb.
- **Senior:** Connects numbers to real limits across normal and attack states:
  - **Per-PoP sizing:** ~14k to 35k RPS per PoP (skewed toward Tier-1 metros), ~200k to 500k concurrent TLS connections per PoP; at ~15 KB/conn kernel+proxy memory, ~3 to 7.5 GB RAM/PoP for connection state -> easily fits on a small HA cluster of L4 (XDP/Maglev) + L7 (`wren-proxy`) nodes per PoP.
  - **Spillover math (minute 20):** If `us-east` carries ~40% of global checkout traffic (~100k RPS) and `us-west` carries ~25% (~62k RPS) with 1.5x headroom (~31k spare RPS), draining 100% of `us-east` to `us-west` alone **will melt `us-west`**. Traffic must split across multiple healthy origins (e.g., `us-west` + `eu-west` for non-EU reads/writes where legal, or shed non-critical load while capping spillover).
  - **2M RPS L7 flood:** ~110k to 200k RPS per targeted PoP (8x normal) -- cannot forward to origins; must be absorbed and rejected at the edge L7/eBPF tier in microseconds.

### Area 3: Design
- **Weak:** Relies purely on GeoDNS with 60s TTLs pointing directly to origin load balancers, with no separation of L4/L7, no edge-to-origin pooling, and a centralized synchronous control plane on the request path.
- **Acceptable:** Designs Anycast BGP edge PoPs -> L4 load balancer -> L7 reverse proxy (`wren-proxy`) with TLS 1.3 termination, edge cache, WAF/rate limiter, and health-checked routing to regional origins over persistent mTLS tunnels.
- **Senior:** Designs a resilient, decoupled multi-layer edge:
  - **Global Ingress:** Anycast BGP announces Ledger's IPv4/IPv6 prefixes from all 18 PoPs (for <15s PoP failover independent of ISP DNS caches), optionally paired with GeoDNS/regional Anycast prefixes for fine-grained traffic engineering and EU residency steering.
  - **Inside Each PoP:** Kernel/eBPF XDP filter (drops SYN/UDP floods at line rate) -> consistent-hashing L4 load balancer (Maglev/IPVS + ECMP so adding/removing a proxy node does not reset all connections) -> L7 `wren-proxy` pool (TLS 1.3, HTTP/2 & HTTP/3, JWT validation, WAF/bot scoring, edge cache, mTLS persistent connection pools to origins).
  - **Smart Origin Steering:** Per-service origin pools (not just per-region) combining active synthetic probes with **passive outlier detection** (real request latency and 5xx/timeout rates) so `wren-proxy` steers `phoenix-checkout` away from `us-east` while keeping `phoenix-api` local.
  - **Decoupled Control Plane:** Control plane pushes signed, versioned routing/WAF bundles to PoPs via pull/stream; PoPs run autonomously on last-known-good config if the control plane is unreachable.

### Area 4: Failure and Recovery
- **Weak:** Uses only TCP `/healthz` checks (completely missing the gray failure), relies on static per-IP rate limits (ineffective against 80k residential IPs), and lets flapping BGP sessions oscillate traffic.
- **Acceptable:** Adds L7 synthetic checks, circuit breakers on origins, WAF rules for the botnet, and BGP route withdrawal for Frankfurt.
- **Senior:** Solves all three minute-20 crises cleanly:
  - **Gray failure (`us-east` `phoenix-checkout`):** Passive outlier detection + per-service health scoring in `wren-proxy` detects 35% 8-second timeouts within 10 to 15 seconds, drains ONLY `phoenix-checkout` from `us-east` (keeping `phoenix-api` local), enforces **origin capacity-aware weighted spillover** + retry budgets (<=10%, never retrying non-idempotent POST `/v1/checkout` blindly!) so `us-west` does not cascade-fail.
  - **2M RPS distributed L7 flood (80k IPs):** Layer defenses at the edge: JA4/TLS fingerprint + HTTP header anomaly scoring, ASN/subnet and route-level token buckets (`/v1/checkout` global + per-ASN budgets), valid-session/JWT prioritization (let authenticated users and established sessions through first), and adaptive JS/cryptographic challenge or tarpit for unauthenticated/anomalous traffic -- rejecting floods at the edge before touching origin pools.
  - **Flapping Frankfurt PoP:** Local PoP health daemon monitors upstream transit packet loss/RTT (not just BGP session state); on sustained 40% packet loss, it **gracefully drains and withdraws BGP announcements** (with hysteresis / hold-down timer, e.g., stay withdrawn for 5 to 10 minutes until transit is clean) so BGP stops flapping; neighboring European PoPs absorb the traffic seamlessly via Anycast while consistent hashing inside healthy PoPs keeps existing TCP sessions intact.

### Area 5: Trade-Offs and Communication
- **Weak:** Confuses DNS failover with Anycast failover, or tries to build a global synchronous rate-limiter across 18 PoPs (adding WAN latency to every request).
- **Acceptable:** Explains Anycast vs GeoDNS trade-offs, local vs global rate limiting, and caching boundaries.
- **Senior:** Explicitly weighs key trade-offs: Anycast (instant L3 failover, DDoS absorption, ignores bad DNS caches) vs GeoDNS (fine-grained capacity steering, avoiding suboptimal BGP paths); eventually-consistent gossip/local edge rate-limiters (microsecond latency, slight overshoot) vs centralized counters (too slow, SPOF); and why non-idempotent POST retries at the edge are dangerous without idempotency keys.

### What Separates a Senior Answer from an Acceptable One
- **Per-service passive outlier detection:** Acceptable answers check `/healthz` per region. Senior answers know gray failures pass `/healthz` and use passive real-traffic error/timeout telemetry scoped **per service** (`phoenix-checkout` vs `phoenix-api`).
- **Spillover capacity math:** Senior answers calculate whether `us-west` can actually absorb `us-east`'s load before draining 100% of traffic there, preventing a classic cascading regional meltdown.
- **BGP flapping hygiene:** Senior answers know a flapping PoP is worse than a dead PoP (TCP resets + route convergence churn) and apply transit-loss detection + route withdrawal with hold-down hysteresis.
- **Distributed botnet defense beyond IP blocking:** Senior answers recognize 80k residential IPs defeat per-IP limits and combine TLS/JA4 fingerprinting, authenticated-user priority lanes, and route-level load shedding at the edge.
- **Retry storm prevention:** Senior answers enforce strict retry budgets (e.g., max 10%) and never auto-retry non-idempotent `/v1/checkout` POSTs without an idempotency key.

### Five Hard Follow-Up Questions

1. **Change control:** You need to push a new WAF rule set and routing table change to `wren-proxy` across all 18 PoPs. A bad regex or broken route in one commit once took down a competitor's entire global edge. How do you make edge config rollouts safe?
   - *Strong answer:* Validate every config change in CI (syntax, schema, regex ReDoS check, golden request-routing test suite) and compile into an immutable signed bundle. Roll out via **canary PoP -> 10% PoPs -> 50% -> 100%** with automated 2-minute health gates watching edge 5xx, WAF block-rate delta, and origin error rate; auto-revert to the previous local bundle if thresholds trip, and support **shadow/log-only mode** for new WAF rules before enabling blocking.

2. **Blast radius:** During the `us-east` gray failure, draining 100% of `phoenix-checkout` traffic to `us-west` pushes `us-west` past its 1.5x headroom, causing `us-west` latency to spike too. How does your traffic steering prevent cascading regional collapse?
   - *Strong answer:* Implement **capacity-aware traffic steering and origin load shedding**: each origin advertises real-time utilization/headroom to edge PoPs; edge PoPs cap spillover to `us-west` at its safe ceiling, spread eligible non-EU spillover across multiple healthy origins, and apply **priority load shedding** at the edge (drop low-priority background/catalog/unauthenticated traffic before rejecting authenticated `phoenix-payments` requests) while keeping circuit breakers tripped on overloaded pools.

3. **Rollback:** A new `wren-proxy` release rolls out to 6 PoPs and introduces a subtle HTTP/3 QUIC memory leak that degrades TLS handshakes after 20 minutes. How do you detect it, stop propagation, and roll back without dropping 4 million live connections?
   - *Strong answer:* Continuous per-PoP telemetry (memory slope, QUIC handshake latency, connection reset rate) trips the rollout halt gate before reaching the remaining 12 PoPs. Roll back in affected PoPs using **graceful socket handoff / dual-process drain** (or node-by-node L4 Maglev drain where new connections hit rolled-back nodes while existing HTTP/2/3 sessions drain cleanly over 30 to 60 seconds, with HTTP/3 Alt-Svc temporarily disabled if needed to fall back cleanly to HTTP/2).

4. **Global rate limiting without WAN latency:** You want to enforce a global rate limit of 100 requests/minute per API key across all 18 PoPs, but calling a central Redis in `us-east` on every request would destroy your 40 ms latency SLO. How do you implement it?
   - *Strong answer:* Use **local in-memory token buckets in each PoP** with asynchronous periodic state sync (gossip or regional aggregator every 1 to 2 seconds) that computes approximate global counts and adjusts each PoP's local quota dynamically. Accept a small bounded overshoot during the 1 to 2 second sync window in exchange for zero WAN latency on the hot path and full resilience if the sync bus fails.

5. **Origin bypass protection:** An attacker discovers the raw cloud IP address of your `us-east` origin load balancer and sends the 40 Gbps flood directly to the origin, bypassing all 18 edge PoPs. How do you prevent that?
   - *Strong answer:* Origins must not be reachable from the open internet at all: place origins in private subnets reachable only over private backbone/peering or WireGuard/IPsec tunnels from edge PoPs (or restrict cloud security groups strictly to edge PoP egress CIDRs) AND enforce **mandatory mTLS with short-lived edge client certificates** at the origin ingress so any spoofed or direct internet packet is dropped at L4/TLS before reaching `phoenix-*`.

### Prove It

Build and test the core routing and proxy mechanics from this design in the matching `dayzero` labs:
- **Lab 11 (`labs/two-sites-one-service`):** Route an anycast service across two sites with BGP and FRR, testing automatic VIP failover (`make start LAB=two-sites-one-service`).
- **Lab 16 (`labs/edge-proxy`):** Build `wren-proxy`, a Go reverse proxy with rate limiting, retries, timeouts, and circuit breaking (`make start LAB=edge-proxy`).
<!-- /dayzero:scoring -->