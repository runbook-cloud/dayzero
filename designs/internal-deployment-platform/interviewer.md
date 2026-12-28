# Interviewer Guide: An Internal Deployment Platform for Hundreds of Teams

Spoiler file for `tools/practice`. Do not read directly before completing the drill.

<!-- dayzero:facts -->
### topic: scale-and-teams | aliases: scale, teams, engineers, services, deployments, volume, clusters, how many, throughput
Ledger has 250 engineering teams (~1,800 engineers) operating 1,200 microservices across 60 Kubernetes clusters in 3 regions (`us-east`, `eu-west`, `ap-south`), with dev, staging, and production environments. Teams execute roughly 4,000 production deployments per week (~800/day, peaking at 250 deployments/hour on Tuesday-Thursday afternoons) and onboard 15 to 20 new services per month. Roughly 80% of services are standard Go/Java/TypeScript HTTP or gRPC workloads; 20% have specialized needs (stateful databases, GPU workers, custom networking).

### topic: developer-experience-and-golden-paths | aliases: golden path, portal, templates, onboarding, self service, dx, escape hatch, backstage, wren-portal
Target time-to-first-deploy for a new service is under 30 minutes (down from 2 weeks) via `wren-portal` self-service templates that scaffold repo, CI pipeline, SLO alerts, container build, and GitOps config automatically. Teams must NOT be forced to hand-write raw Kubernetes YAML or Terraform for standard services, yet the 20% of specialized teams need a documented, policy-checked escape hatch so the platform does not become a bottleneck.

### topic: ci-cd-and-supply-chain | aliases: ci, cd, pipeline, signing, sbom, provenance, artifacts, supply chain, security, build, deploy
CI (building, testing, vulnerability scanning, SBOM generation, and cryptographic image signing) and CD (promoting immutable image digests into clusters) must have a strict security boundary: CI runners must NEVER hold production cluster write credentials. Production clusters must admit ONLY container images signed by Ledger's trusted build identity with verified provenance and zero unwaived critical CVEs.

### topic: gitops-and-progressive-delivery | aliases: gitops, argo, flux, canary, rollout, promotion, environments, drift, reconciliation
Production state must be declaratively reconciled from Git (OpenGitOps model: Argo CD or Flux) so manual `kubectl apply` drift is detected and reverted automatically. Standard promotion flows `dev -> staging -> canary (5% prod) -> regional waves (us-east, eu-west, ap-south)` with automated SLO/error-rate gates and automatic rollback on regression. Target commit-to-production lead time for a standard service is under 20 minutes.

### topic: multi-tenancy-and-isolation | aliases: tenancy, tenants, isolation, rbac, namespaces, quotas, noisy neighbor, security, network policy
Multiple teams share each production cluster (average 20 services per cluster). Hard tenancy boundaries are required: namespace-per-service-per-environment, least-privilege RBAC (developers have read-only access in prod, zero `cluster-admin`), Pod Security Admission (`restricted` profile), default-deny NetworkPolicies, and ResourceQuotas/LimitRanges so one team cannot starve another. Payment-tier services (`phoenix-payments`, `phoenix-ledger`) run on dedicated PCI-isolated clusters.

### topic: infrastructure-provisioning | aliases: infra, infrastructure, database, postgres, redis, kafka, crossplane, terraform, opentofu, resources
Services frequently need managed backing resources (Postgres databases, Redis caches, Kafka topics, S3 buckets, IAM roles). Self-service provisioning of these resources must happen through declarative platform APIs (for example Crossplane XRDs/Compositions or vetted OpenTofu modules triggered via GitOps) with cost tags, encryption defaults, and automated backup policies baked in.

### topic: policy-and-compliance | aliases: policy, compliance, audit, admission, kyverno, opa, gatekeeper, approvals, soc2, pci, change control
Ledger is regulated (SOC2/PCI): every production deployment requires an immutable audit trail linking Git commit SHA, code reviewer (separation of duties: author cannot self-approve prod), signed image digest, vulnerability scan result, and cluster reconciliation timestamp, retained for 7 years. Policy checks must run both shift-left (in PR/CI) and at runtime admission (Kyverno/Gatekeeper/CEL) so nothing bypasses enforcement.

### topic: availability-and-blast-radius | aliases: availability, slo, sla, outage, blast radius, control plane, hub, spoke, failure
Platform control-plane availability SLO is 99.9% (deployment pipeline outages must never affect already-running `phoenix-*` production traffic). A failure of `wren-portal`, CI runners, or the central GitOps hub must not disrupt live workloads, and a bad platform template update must never simultaneously roll out to all 1,200 services.

### topic: observability-and-dora | aliases: observability, metrics, dora, cost, opencost, finops, adoption, visibility, dashboard
Leadership and engineering managers want automated DORA metrics (deployment frequency, lead time for changes, change failure rate, MTTR) plus per-team cloud/cluster cost attribution (OpenCost/FinOps) surfaced inside `wren-portal` so teams see the cost and reliability impact of their services.

### topic: team-and-operations | aliases: team, operations, maintenance, upgrades, support, scale, platform team
A 15-engineer platform team builds and supports this platform for 1,800 engineers (120:1 ratio). Every workflow must be self-service and API-driven; ticket queues or manual PR reviews by the platform team for routine deployments are explicitly forbidden.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change

Two high-pressure events hit the platform in the same week:
1. **Zero-day base-image CVE:** A critical OpenSSL vulnerability (CVSS 9.8) lands in the shared base image used by **850 of Ledger's 1,200 services**. Security mandates rebuilding, re-signing, and rolling out all 850 services to production within **12 hours** while preserving separation-of-duties audit trails and zero customer-facing outages.
2. **GitOps hub failure + secret leak attempt:** Halfway through the mass rebuild, the central GitOps hub cluster suffers a 2-hour outage, AND a frustrated product engineer tries to push a hotfix directly with `kubectl apply` using a leaked CI token and an unsigned image to bypass the stuck pipeline.

Adapt your design for the remaining 25 minutes:
- How do you rebuild, verify, and safely roll out **850 services in 12 hours** without saturating CI, triggering 850 simultaneous prod canary rollouts, or drowning the 15-person platform team?
- How do you keep production deployments possible (or cleanly fail over) during a **2-hour central GitOps hub outage** without weakening supply-chain security?
- How does your platform block the unauthorized `kubectl apply` and unsigned image attempt while providing a safe, auditable break-glass path for genuine emergencies?
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide

### Area 1: Requirements
- **Weak:** Designs a single Jenkins/GitHub Actions script that runs `helm upgrade` with a shared `cluster-admin` kubeconfig without clarifying scale (250 teams / 1,200 services), CI/CD trust boundary, multi-tenancy, compliance/SOC2, or self-service infra.
- **Acceptable:** Asks about team count, deployment frequency, golden paths, GitOps delivery, policy enforcement, and basic RBAC before proposing an architecture.
- **Senior:** Quickly pins down the core tensions: 120:1 developer-to-platform ratio (zero manual tickets), strict CI vs CD trust boundary, 80% golden path vs 20% policy-checked escape hatch, PCI/SOC2 separation of duties, declarative infra provisioning, and blast-radius isolation of platform template updates.

### Area 2: Numbers
- **Weak:** Ignores CI build concurrency, GitOps reconciliation load, or the 850-service CVE rebuild math.
- **Acceptable:** Estimates normal load (~800 deploys/day, 250/hour peak) and notes that 850 rebuilds in 12 hours (~71 deploys/hour average, or bursty 300+ builds/hour) requires autoscaling CI runners and wave concurrency limits.
- **Senior:** Connects numbers to real operational limits:
  - **12-hour CVE rebuild math (minute 20):** 850 services x ~5 min build/scan = ~71 runner-hours (easily fits in 2-3 hours on 30-50 autoscaled CI runners, provided layer caching + registry mirrors avoid upstream rate limits).
  - **Rollout wave math:** 850 services across 60 clusters = ~14 services/cluster; rolling all 850 at once causes massive pod churn, image pull storms, and noisy alerts. Bounding to e.g. 20-30 concurrent service rollouts with 10-minute canary verification finishes 850 services in ~5 to 6 hours cleanly inside the 12-hour window!
  - **GitOps controller load:** 1,200 services x 3 envs = 3,600 Applications/Kustomizations; a single hub controller polling Git naively melts CPU/API server unless webhook-driven, sharded per region, or decentralized to in-cluster pull agents.

### Area 3: Design
- **Weak:** Central push-based CI deploying directly to clusters with static kubeconfigs, hand-copied Helm charts in 1,200 repos, and no admission policies.
- **Acceptable:** Combines `wren-portal` (Backstage) for service catalog and scaffolding, GitHub Actions/Tekton CI with Cosign signing + SBOM, GitOps (Argo CD / Flux) for CD, Crossplane/OpenTofu for backing infra, and Kyverno/OPA for admission control.
- **Senior:** Designs a layered, decoupled, policy-enforced platform:
  - **Golden Path + Abstraction Layer:** `wren-portal` scaffolds a thin, versioned **App Contract** (e.g., `service.yaml` declaring ports, resources, SLO, backing DB/cache) referencing centrally versioned platform templates/Compositions (pinned by semver, never unpinned `main`!) so platform teams can ship security/base-image fixes without forcing 250 teams to edit raw YAML, while still allowing a policy-checked escape hatch for the 20% specialized workloads.
  - **Zero-Trust CI -> CD Boundary:** CI builds in ephemeral runners, generates SBOM + SLSA provenance, scans CVEs, signs image digest with short-lived OIDC/Sigstore identity, and opens/updates a GitOps release PR (or OCI artifact). CI has **zero cluster credentials**.
  - **Decentralized / Regional GitOps Pull Agents:** Instead of one global hub SPOF, run regional/in-cluster GitOps reconcilers (Flux or regional Argo CD shards) pulling signed OCI/Git release artifacts, paired with Argo Rollouts/Flagger for automated canary/blue-green metric gates.
  - **Defense-in-Depth Policy:** Same policy rules (Kyverno/OPA/CEL) run in CI (fast PR feedback) AND at Kubernetes admission (signed image digest required, non-root PSA `restricted`, resource limits, owner labels, no `:latest` tags).

### Area 4: Failure and Recovery
- **Weak:** Has no answer for rebuilding 850 services safely, leaves a single global GitOps hub as a 2-hour deployment SPOF, or allows engineers to `kubectl apply` unsigned images in emergencies.
- **Acceptable:** Mentions automated PR bots for base-image updates, regional GitOps redundancy, and RBAC + admission webhooks blocking unsigned images.
- **Senior:** Solves all three minute-20 crises cleanly:
  - **850-service CVE rollout in 12h:** Platform team publishes the patched signed base image digest; an automated **Fleet Patch Orchestrator** triggers CI rebuilds in prioritized waves (Tier-0 internet-facing/PCI services first, then internal) with **pre-authorized security-patch policy approval** (maintaining SOC2 auditability via Security Director approval ticket + automated CI test/scan pass, avoiding 850 manual human rubber-stamps), bounded rollout concurrency per cluster/region, and automatic halt if canary error rate spikes.
  - **2-hour GitOps hub outage:** Because live workloads do not depend on the GitOps hub, production traffic stays 100% healthy. Running **regional/in-cluster GitOps pull reconcilers** (or promoting a warm standby hub) means deployments continue via Git/OCI directly without the central UI hub!
  - **Blocking rogue `kubectl apply` + safe break-glass:** Three layers stop the rogue hotfix: (1) CI tokens have zero Kubernetes RBAC; (2) human developers have read-only prod RBAC; (3) Kubernetes admission controller (Kyverno/Policy Controller) rejects any unsigned image digest even if someone somehow had `apply` rights. For genuine emergencies, provide a **time-bounded break-glass workflow** (JIT elevated approval logged in SIEM/audit, still requiring a signed CI build or explicit Security-approved exception) that auto-reverts to GitOps once the incident closes.

### Area 5: Trade-Offs and Communication
- **Weak:** Over-abstracts everything so specialized teams cannot ship, or gives everyone raw `kubectl` access with no guardrails.
- **Acceptable:** Explains push vs pull GitOps, golden path vs flexibility, and shift-left vs runtime admission checks.
- **Senior:** Explicitly weighs key trade-offs: **hub-and-spoke Argo CD** (unified UI, simpler visibility, hub SPOF) vs **in-cluster Flux / regional Argo shards** (zero central SPOF, better blast-radius isolation, needs aggregated UI in `wren-portal`); **versioned template pinning** (prevents one bad template change from breaking 1,200 services at once, requires automated PR/wave upgrades) vs unpinned central templates; and **OCI-backed GitOps artifacts** vs polling 1,200 Git repos directly.

### What Separates a Senior Answer from an Acceptable One
- **Strict CI vs CD security boundary:** Acceptable answers run `kubectl` from CI. Senior answers guarantee CI runners have zero production cluster credentials and enforce cryptographic image signature + provenance verification at Kubernetes admission.
- **Blast-radius isolation of platform updates:** Senior answers pin golden-path templates and Crossplane Compositions by immutable version so a bad platform change rolls out in canary waves rather than breaking all 1,200 services simultaneously.
- **Decentralized GitOps resilience:** Senior answers avoid making a single central GitOps hub a SPOF for emergency deployments during an outage.
- **SOC2-compliant mass security patching:** Senior answers design an auditable automated security-patch wave mechanism so 850 services can patch in 12 hours without bypassing separation of duties or creating 850 manual review bottlenecks.
- **Escape hatch without bypassing policy:** Senior answers let the 20% specialized teams drop down to custom Kubernetes manifests while still enforcing the exact same admission policies (signed images, PSA `restricted`, quotas, audit trail).

### Five Hard Follow-Up Questions

1. **Change control:** The platform team wants to upgrade the shared `phoenix-service` Helm/Crossplane template used by 900 services (for example, changing default ingress annotations or sidecar resource limits). How do you roll that out without breaking 900 services at once?
   - *Strong answer:* Publish the template as an immutable semver release (`v2.4.0`). Test against golden integration clusters in CI, then roll out via automated PRs/wave promotion (canary platform services -> 5% low-tier services -> 25% -> 100%) using `wren-rollout` or Renovate/GitOps waves, with automated rollback if pod crash-loop or 5xx rates rise. Never point live production services at an unpinned `main` branch of a platform template.

2. **Blast radius:** One team misconfigures an HPA or memory request on a shared cluster and tries to spin up 500 pods, threatening to starve the other 19 services on that cluster. How does the platform stop them?
   - *Strong answer:* Enforce per-namespace `ResourceQuota` (CPU, memory, pod count, PVC count) and `LimitRange` (mandatory requests/limits), require `PriorityClass` tiers (protecting critical system and `phoenix-payments` pods over dev/batch), and enforce `PodDisruptionBudgets` + admission validation rejecting unbounded HPA `maxReplicas` above namespace quota.

3. **Rollback:** A new Kyverno admission policy rolled out to all 60 clusters has a buggy CEL/JMESPath expression that rejects valid `phoenix-checkout` pods during an autoscaling event, blocking scale-out. How do you detect it, protect live scaling, and roll back cleanly?
   - *Strong answer:* Always deploy new admission policies in **`Audit` mode first** (never straight to `Enforce`) across canary clusters for 24-48 hours while monitoring policy-violation metrics; configure webhook `failurePolicy: Ignore` vs `Fail` deliberately per policy risk class and exclude `kube-system`/critical namespaces from experimental rules. If an enforced policy misbehaves, revert the GitOps policy commit immediately (propagating in <60s) or flip the policy to `Audit` mode via emergency wave.

4. **Multi-tenant Crossplane / IaC drift:** A developer manually modifies an RDS Postgres security group in the cloud console during an incident, or deletes a Crossplane Claim accidentally. How do you protect stateful backing infrastructure from accidental deletion?
   - *Strong answer:* Set `deletionPolicy: Orphan` (or explicit two-step delete protection + backup snapshot before destroy) on production database Compositions so deleting a Git manifest or Kubernetes Claim never drops a production database; run continuous drift detection (Crossplane reconciliation / scheduled `tofu plan`) that alerts on out-of-band console edits and restricts human cloud-console access to read-only.

5. **Measuring platform success (DORA + adoption):** After 6 months, only 40% of teams have migrated onto the new platform because they say it feels slower than their old scripts. How do you diagnose why and drive adoption without a top-down mandate?
   - *Strong answer:* Instrument funnel metrics in `wren-portal` and CI/CD (lead time per stage, build queue wait, policy rejection reasons, escape-hatch usage, DORA metrics comparing platform vs legacy teams). Fix the top friction points directly (e.g., slow container builds, confusing policy error messages, missing escape hatches for stateful/cron workloads), pair with 3 high-visibility product teams to prove <20m lead time and zero-toil upgrades, and let measurable velocity + reliability gains pull adoption.

### Prove It

Build and test the core self-service platform, developer portal, and signed CI/CD mechanics from this design in the matching `dayzero` labs:
- **Lab 14 (`labs/commit-to-cluster`):** Build an end-to-end signed CI/CD pipeline with SBOMs, vulnerability gates, and admission verification (`make start LAB=commit-to-cluster`).
- **Lab 28 (`labs/portal-for-developers`):** Configure and extend a Backstage developer portal (`wren-portal`) with software templates and catalog entities (`make start LAB=portal-for-developers`).
- **Lab 29 (`labs/self-service-platform`):** Build a multi-tenant self-service platform with Crossplane, Flux, Kyverno, OpenCost, and DORA metrics (`make start LAB=self-service-platform`).
<!-- /dayzero:scoring -->