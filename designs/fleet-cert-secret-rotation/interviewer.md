# Interviewer Guide: Certificate and Secret Rotation Across a Fleet

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: fleet-and-scale | aliases: scale, fleet, clusters, pods, workloads, count, volume, certs, secrets, how many
Ledger operates 400 Kubernetes clusters and 2,000 legacy VMs across 4 regions (`us-east`, `us-west`, `eu-west`, `ap-south`), running ~150,000 active workload pods (representing 1,200 distinct services) plus 300 public/partner TLS domains, 800 Postgres/Redis database instances, and 250 external partner API keys/OAuth secrets. During peak deploys or autoscaling events, up to 3,000 new pods start per minute globally.

### topic: credential-types-and-ttls | aliases: types, ttl, lifetime, rotation, schedule, mtls, tls, database, api keys, certificates
Four credential classes require different lifetimes and rotation mechanics:
1. **Internal service-to-service mTLS (SPIFFE/X.509 SVIDs):** Short-lived **1-hour to 24-hour** leaf certificates, auto-rotated at 50% lifetime with zero pod restarts.
2. **External public TLS certificates (`wren-proxy` edge):** 90-day ACME/public-CA certificates, auto-renewed at day 60 (30 days before expiry).
3. **Dynamic database credentials (Postgres/Redis):** Short-lived leased credentials (1 to 24 hours) OR dual-slot rotating service passwords (rotated every 30 days) for legacy apps that cannot reconnect dynamically.
4. **Static third-party partner API keys (bank gateways, card networks):** External partners often support at most 2 active keys at once and require coordinated dual-key rotation every 90 days (or emergency rotation in <1 hour).

### topic: zero-downtime-and-overlap | aliases: zero downtime, overlap, dual key, grace period, reload, restart, connection, revocation
Rotating a CA root/intermediate, database password, or partner API key must NEVER drop in-flight `phoenix-payments` requests. Services need hot-reloadable TLS/secret delivery (SDS/mounted tmpfs + file watcher or sidecar proxy) without mandatory pod restarts, and every rotation must use a **multi-phase overlap window** (add new trust/key -> switch writers/clients -> drain old -> revoke old) so no race condition breaks active connections.

### topic: pki-hierarchy-and-hsm | aliases: pki, ca, root, intermediate, hsm, offline, trust bundle, chain, spiffe, cert-manager
Ledger runs a 3-tier internal PKI:
- **Offline Root CA** (10-year lifetime, private key locked inside FIPS 140-3 HSM, never online).
- **Regional Intermediate CAs** (1-year lifetime, HSM-backed, one per region so a single regional compromise is isolated).
- **Cluster Issuing CAs** (7 to 30-day lifetime, held in memory/encrypted by `cert-manager` or SPIRE Server per cluster) that sign 1-hour to 24-hour workload leaf certs locally.

### topic: availability-and-control-plane-outage | aliases: availability, slo, outage, partition, vault, spire, resilience, cache, survival
Secret and certificate control-plane availability SLO is 99.99%. Hard resilience rule: if the central Vault/KMS or regional CA goes completely offline for **4 hours**, all 150,000 running workloads MUST keep serving traffic with zero interruptions (valid leaf certs and cached secrets must outlast control-plane outages, and renewal jitter must prevent a thundering herd when the CA returns).

### topic: security-and-secret-zero | aliases: security, secret zero, bootstrap, attestation, identity, oidc, spiffe, kms, encryption, memory
How does a pod prove who it is to fetch its first secret ("Secret Zero")? No static bootstrap tokens baked into container images or Git! Workloads attest using platform-native cryptographic identity (Kubernetes projected ServiceAccount OIDC tokens / SPIRE node + workload attestation / cloud instance identity documents). Secrets must never be written to unencrypted node disks (use `tmpfs` memory volumes or in-memory Envoy SDS / sidecar delivery) and must never appear in environment variables or logs.

### topic: revocation-and-compromise | aliases: revocation, crl, ocsp, compromise, leak, emergency, invalidation, short lived
Standard X.509 CRLs and OCSP checks do not scale reliably across 150,000 pods and introduce latency/availability failure modes on the hot path. Internal mTLS relies primarily on **short-lived leaf certificates (1h-24h)** plus emergency Intermediate CA rotation / trust-bundle update when a cluster CA is compromised. Compromised database or partner keys must be revocable fleet-wide within 15 to 60 minutes.

### topic: legacy-apps-and-vms | aliases: legacy, vm, reload, restart, static, env, compatibility, migration
About 70% of `phoenix-*` services use an Istio/Envoy sidecar or SDK that hot-reloads mTLS certs and dynamic secrets seamlessly. About 30% (older Java/Python services and legacy VMs) read database passwords once at process startup and require a rolling restart (respecting PodDisruptionBudgets) to pick up a rotated secret.

### topic: compliance-and-audit | aliases: compliance, audit, pci, soc2, logs, tracking, inventory, expiry
PCI-DSS and SOC2 require a complete real-time inventory of every certificate and secret across all 400 clusters (owner, issuer, expiry, last rotated timestamp) and immutable audit logs of every secret read, issuance, and revocation retained for 7 years. No secret values may ever be logged.

### topic: team-and-operations | aliases: team, operations, monitoring, alerts, expiry, metrics
An 8-engineer security-infrastructure team operates the PKI and secret platform. They need automated alerting well before any cert expires (e.g., <30% lifetime remaining, or <14 days for public 90d certs) and zero-touch routine rotations.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

A security incident hits on Friday afternoon:
1. **Compromised cluster issuing CA + leaked DB secret:** An attacker gains root access to a worker node in one `us-east` cluster (`cluster-us-east-42`) and exfiltrates both (a) a `phoenix-payments` database credential shared across 60 pods in that cluster and (b) the cluster's Issuing CA private key (valid for 14 more days).
2. **Thundering-herd renewal risk:** Security demands revoking the compromised cluster CA and rotating the `phoenix-payments` database password **within 30 minutes** across all affected workloads -- without taking `phoenix-payments` offline (99.99% SLO) and without overloading the regional Intermediate CA if 150,000 pods renew certs simultaneously.

Adapt your design for the remaining 25 minutes:
- Walk through the exact **zero-downtime rotation sequence** for the leaked `phoenix-payments` database password (including legacy pods that only read passwords at startup).
- How do you revoke the compromised `cluster-us-east-42` Issuing CA and issue a clean replacement within 30 minutes without breaking mTLS across the other 399 healthy clusters?
- How do you stop a fleet-wide trust-bundle update or emergency re-issuance from creating a CA signing thundering herd?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Proposes storing static secrets in Kubernetes Secrets / HashiCorp Vault with a cron job that overwrites passwords and restarts pods, without clarifying Secret Zero, PKI hierarchy, dual-key overlap, legacy apps, or 4-hour control-plane outage survival.
- **Acceptable:** Clarifies fleet scale (400 clusters / 150k pods), the 4 credential classes, short-lived mTLS certs, Vault/cert-manager/SPIRE, and dual-key rotation.
- **Senior:** Systematically uncovers the critical constraints: 3-tier PKI (offline HSM root -> regional intermediate -> cluster issuer) for blast-radius isolation, Secret Zero via workload attestation (no static tokens), 4-hour control-plane outage survival (leaf TTL > outage window), 30% legacy apps needing PDB-safe rolling restarts, and why short-lived certs beat CRL/OCSP on the mTLS hot path.

### Area 2: Numbers
- **Weak:** Ignores signing rate math, renewal jitter, or pod restart timing for legacy apps.
- **Acceptable:** Estimates steady-state signing load (150k pods rotating every 12h = ~3.5 certs/sec average, plus 3,000 pod starts/min = ~50 certs/sec peak) and notes that ECDSA P-256 signing is fast.
- **Senior:** Connects signing math and timing budgets directly to resilience:
  - **Steady-state vs thundering-herd signing:** 150k pods with 12h TTL rotating at 50% lifetime = ~3.5 CSRs/sec steady state. Even if all 150k pods re-sign during an emergency over 15 minutes (900s) with jitter, that is **~167 CSRs/sec globally** (~40 CSRs/sec per regional Intermediate CA; modern ECDSA P-256 on HSM/KMS does 1,000-5,000 signs/sec -- easily absorbed IF cluster issuers sign locally and jitter spreads renewals!). Without jitter, 150k pods hitting one central CA in 1 second **melts the CA API server and TLS stack**.
  - **30-minute DB rotation budget:** 60 `phoenix-payments` pods with `maxUnavailable: 10%` (6 pods at a time) taking 30s per pod to start and pass readiness -> 10 batches x 30s = **5 minutes** to roll all 60 pods onto the new DB password, leaving plenty of buffer to drain old connections and revoke the leaked password within 30 minutes!

### Area 3: Design
- **Weak:** One global online Root CA signing all 150k pods directly, static Vault tokens in Git/env vars, and single-slot password overwrites.
- **Acceptable:** Uses 3-tier PKI (offline root, regional intermediate, per-cluster SPIRE/`cert-manager` issuer), Envoy SDS / `tmpfs` secret mounts, Vault dynamic DB secrets (or External Secrets Operator + dual-slot passwords), and OIDC workload attestation.
- **Senior:** Designs a resilient, zero-downtime, least-privilege identity and secret architecture:
  - **Secret Zero & Attestation:** Workloads authenticate via projected Kubernetes OIDC tokens (bound to namespace + ServiceAccount + pod UID) or SPIRE node/workload attestation; zero static tokens on disk or in Git.
  - **3-Tier PKI + Local Issuance:** Offline HSM Root -> Regional HSM Intermediates -> Per-Cluster Issuing CAs (with **Name/Path Constraints** or SPIFFE trust-domain scoping!) -> 1-hour to 12-hour leaf SVIDs delivered in memory via Envoy SDS (zero disk writes, zero restarts). Because cluster issuers sign locally, a 4-hour regional CA outage causes zero disruption to running pods or pod scaling!
  - **Dual-Slot / Dynamic Secret Rotation:** Prefer **dynamic per-pod leased DB credentials** (Vault DB engine creates unique short-lived DB user per pod; revoking a compromised pod's lease kills only that pod!). For shared/legacy credentials and partner API keys, implement a **4-stage Dual-Slot State Machine**:
    1. `PROVISION_NEW` (create Slot B credential alongside active Slot A in DB/partner).
    2. `ROLLOUT` (deliver Slot B to pods via `tmpfs`/agent; trigger PDB-safe rolling restart for legacy apps).
    3. `VERIFY_DRAIN` (confirm zero active DB connections/requests using Slot A via DB `pg_stat_activity` / metrics).
    4. `REVOKE_OLD` (disable and delete Slot A).
  - **Trust Bundle Distribution:** Distribute the active trust bundle (containing both old and new CAs during transitions) via versioned ConfigMaps/SPIRE Bundle API so mTLS handshakes succeed seamlessly across rotations.

### Area 4: Failure and Recovery
- **Weak:** Immediately deletes the leaked DB password (causing instant outage for all 60 pods), or rotates the global Root CA for a single-cluster compromise (unnecessary global blast radius).
- **Acceptable:** Creates a new DB password, rolls pods, then revokes the old password; revokes the compromised cluster CA and issues a new one.
- **Senior:** Traces all three minute-20 actions cleanly:
  - **Zero-downtime DB password rotation (<30 min):** Run the 4-stage dual-slot workflow: (1) create new DB role/password Slot B (or migrate immediately to per-pod dynamic Vault leases); (2) update secret store and trigger a PDB-safe rolling restart of the 60 `phoenix-payments` pods (~5 min); (3) verify via `pg_stat_activity` that all live connections use Slot B (force-terminate only any stuck rogue connection using Slot A); (4) revoke Slot A immediately. Total time: ~8 to 12 minutes, zero dropped payments.
  - **Isolating and revoking `cluster-us-east-42` Issuing CA (<30 min):** Because PKI is 3-tier with **per-cluster Issuing CAs**, the other 399 clusters' CAs are completely unaffected! (1) Quarantine/drain `cluster-us-east-42` (or rebuild compromised node + mint a brand-new Issuing CA keypair for `cluster-us-east-42` from the regional Intermediate CA); (2) publish a **revocation / deny-list update** for the single compromised cluster CA's SKI/serial to the regional trust bundle (removing it from trusted intermediates / pushing a tiny compact CA-only CRL to Envoy/mTLS verifiers -- tiny because it only lists CAs, never 150k leaves!); (3) force-rotate leaf certs on `cluster-us-east-42` only (~375 pods, takes seconds).
  - **Preventing a CA thundering herd:** (1) Only `cluster-us-east-42` needs immediate leaf re-issuance (not all 150k pods!); (2) all workload agents apply randomized renewal jitter (e.g., renew at 50% +/- 15% of TTL) and exponential backoff; (3) regional Intermediate CAs enforce token-bucket rate limits and queue CSRs gracefully while existing valid certs keep serving.

### Area 5: Trade-Offs and Communication
- **Weak:** Treats CRL/OCSP as trivial at 150k pods, or ignores the 30% legacy apps that cannot hot-reload secrets.
- **Acceptable:** Explains short-lived certs vs CRL/OCSP, dynamic vs static DB credentials, and multi-tier PKI blast radius.
- **Senior:** Explicitly weighs key trade-offs: **short-lived leaf certs (1h-12h)** (eliminates per-leaf CRL/OCSP hot-path latency and failure modes, trades a bounded exposure window for high availability) vs **tiny CA-level revocation lists** (fast emergency kill switch for a compromised Issuing CA); **per-pod dynamic DB users** (ideal blast radius, adds DB catalog churn at huge pod-start rates) vs **dual-slot shared credentials** (simple DB catalog, requires coordinated 4-stage rotation); and **leaf TTL > 4h** (guarantees surviving a 4-hour CA outage).

### What Separates a Senior Answer from an Acceptable One
- **4-stage dual-slot rotation with connection-drain verification:** Acceptable answers say "rotate the password and restart pods." Senior answers explicitly verify zero active sessions on Slot A (`pg_stat_activity` / metrics) before revoking Slot A so in-flight payments never fail.
- **Per-cluster Issuing CA isolation + CA-only revocation:** Senior answers avoid touching 399 healthy clusters when `cluster-us-east-42` is compromised, using compact CA-level trust-bundle removal rather than unscalable per-leaf OCSP checks.
- **Secret Zero via cryptographic attestation:** Senior answers eliminate static bootstrap tokens completely using projected Kubernetes OIDC tokens / SPIRE attestation and keep secrets off disk (`tmpfs` / Envoy SDS).
- **Control-plane outage math:** Senior answers size leaf TTLs (e.g., 12h-24h, renewing at 50% = 6h-12h remaining) specifically so a 4-hour Vault/CA outage causes zero workload impact.
- **Honest handling of 30% legacy apps:** Senior answers explicitly pair secret delivery with PDB-aware rolling restarts (e.g., Reloader / immutable secret hash annotation) for apps that only read credentials at startup.

### Five Hard Follow-Up Questions

1. **Change control:** You need to rotate the **Regional Intermediate CA** in `us-east` (approaching its 1-year expiry) affecting 100 clusters and 40,000 pods. Walk through the exact zero-downtime trust-bundle and signing cutover.
   - *Strong answer:* Use a strict **3-phase trust-bundle rollover**: Phase 1 (days ahead): mint `Intermediate-v2` from the Offline Root and add `Intermediate-v2` to every cluster's trust bundle alongside `Intermediate-v1` (verify 100% of clusters trust both via metrics). Phase 2: switch cluster Issuing CAs to chain under `Intermediate-v2` in canary waves (1 cluster -> 10% -> 100%) and let leaf certs naturally rotate onto the new chain. Phase 3 (only after 100% of active leaves chain to `v2` and old TTLs have expired): remove `Intermediate-v1` from the trust bundle.

2. **Blast radius:** A bug in `cert-manager` / SPIRE agent causes renewal requests in `eu-west` to fail silently for 8 hours, and pods are 2 hours away from mass mTLS expiry. How do you detect it early and stop a region-wide outage?
   - *Strong answer:* Alert on **time-to-expiry ratio** (page immediately when any workload cert drops below 35% remaining lifetime, e.g., <4h left on a 12h cert -- catching a broken renewal loop hours before expiry!) plus renewal error-rate spikes. Because renewal starts at 50% lifetime (6h buffer), the on-call has hours to roll back the agent, fail over to the healthy regional CA, or temporarily issue emergency certs from a standby issuer before a single handshake fails.

3. **Rollback:** A new rotation controller release accidentally revokes Slot A on a `phoenix-ledger` database before the legacy pods finish rolling onto Slot B, causing connection auth failures. How do you halt the controller and recover?
   - *Strong answer:* Trip the global rotation controller circuit breaker / pause flag immediately so no other databases rotate. Re-enable Slot A in the database (or keep a soft-disabled grace state for 1 hour before hard deletion so rollback is instant!), verify `phoenix-ledger` reconnects, roll back the controller binary, and add a mandatory pre-revoke gate checking `active_connections(Slot A) == 0` before any future revocation.

4. **Public TLS / ACME rate limits:** Let's Encrypt / public CAs enforce strict per-domain and per-account rate limits (e.g., 50 certs/week per domain). How do you avoid hitting public CA rate limits during a fleet-wide edge rebuild?
   - *Strong answer:* Never let 18 edge PoPs or 400 clusters request ACME certs independently for the same domain! Centralize external ACME issuance in a dedicated regional certificate controller that caches and distributes the signed public cert + key securely to edge PoPs, renew at day 60 (30-day buffer), and maintain a **secondary backup public CA** (e.g., ZeroSSL / DigiCert / Google Trust Services) configured in `cert-manager` so a primary CA outage or rate-limit incident fails over cleanly.

5. **Secret sprawl and auditability:** An engineer accidentally prints a database password or partner API key to stdout logs or commits a secret to a Git repo. How does your platform detect and contain it?
   - *Strong answer:* Combine prevention and rapid response: pre-commit and CI secret scanning blocks commits; OTel Collector log redaction scrubs known secret patterns before log ingestion; and because all internal DB secrets are short-lived dynamic leases (or dual-slot automated rotations), a leaked secret triggers an automated 1-click rotation workflow that invalidates the exposed credential in minutes rather than days.

### Prove It

Build and test the core mTLS workload identity and wave-rollout mechanics from this design in the matching `dayzero` labs:
- **Lab 23 (`labs/trust-between-services`):** Configure Istio mTLS, SPIFFE workload identities, JWT authentication, and zero-downtime certificate rotation (`make start LAB=trust-between-services`).
- **Lab 6 (`labs/fleet-rollout`):** Build `wren-rollout` to stage fleet-wide updates in waves with health gates and automatic halt on failure (`make start LAB=fleet-rollout`).
<!-- /dayzero:scoring -->