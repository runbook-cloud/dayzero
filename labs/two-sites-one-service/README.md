# Lab 11: Route an Anycast Service Across Two Sites with BGP and FRR (`two-sites-one-service`)

## Situation

Ledger serves `phoenix-gateway` behind a single global anycast VIP (`203.0.113.10/32`) advertised simultaneously from two regional data centers (`site-a` in AS `65101` and `site-b` in AS `65102`) to an upstream edge router (`upstream` in AS `65000`). DNS-based failover leaves stale client caches blackholing traffic during regional outages; BGP anycast with Equal-Cost Multi-Path (ECMP) routes traffic dynamically across both healthy sites and drains an unhealthy site in seconds.

Your task is to author the FRRouting (FRR) BGP configurations for `upstream`, `site-a`, and `site-b` so both eBGP sessions establish, `upstream` installs an ECMP multipath route to `203.0.113.10/32` across both sites, client traffic reaches both sites, and withdrawing `site-a` shifts 100% of traffic to `site-b` with zero blackhole.

**Environment:**
- `make up LAB=two-sites-one-service` provisions one 2 GiB Ubuntu 26.04 LTS Lima VM (`dayzero-two-sites-one-service`) with native FRR and four isolated Linux network namespaces wired with point-to-point `veth` links:
  - `client` (`10.10.0.2/24`, default route via `10.10.0.1`)
  - `upstream` (AS `65000`: `10.10.0.1/24` to `client`, `10.10.1.1/30` to `site-a`, `10.10.2.1/30` to `site-b`; `net.ipv4.fib_multipath_hash_policy=1`)
  - `site-a` (AS `65101`: `10.10.1.2/30` to `upstream`, loopback `203.0.113.10/32`, HTTP responder returning `site-a` on port `8080`)
  - `site-b` (AS `65102`: `10.10.2.2/30` to `upstream`, loopback `203.0.113.10/32`, HTTP responder returning `site-b` on port `8080`)
- **Measured memory:** `~572 MiB used` (`2 GiB` VM allocation, `1,378 MiB` available), measured via `limactl shell <vm> -- free -m` inside the Ubuntu 26.04 LTS Lima VM (`vz` on Apple Silicon macOS) with all three per-namespace FRR (`zebra` + `bgpd`) instances and both anycast HTTP responders running.

## Build

Author three FRR configuration files under `work/two-sites-one-service/configs/` and apply them with `work/two-sites-one-service/apply.sh`:

1. **`configs/upstream.conf` (`upstream`, AS `65000`):**
   - `router bgp 65000`, `bgp router-id 10.255.0.1`, `no bgp ebgp-requires-policy`, `bgp bestpath as-path multipath-relax`.
   - Neighbors `10.10.1.2` (`remote-as 65101`) and `10.10.2.2` (`remote-as 65102`), both with `timers 1 3`.
   - Under `address-family ipv4 unicast`: `maximum-paths 2`.
2. **`configs/site-a.conf` (`site-a`, AS `65101`):**
   - `router bgp 65101`, `bgp router-id 10.255.0.11`, `no bgp ebgp-requires-policy`.
   - Neighbor `10.10.1.1` (`remote-as 65000`, `timers 1 3`).
   - Under `address-family ipv4 unicast`: `network 203.0.113.10/32`.
3. **`configs/site-b.conf` (`site-b`, AS `65102`):**
   - `router bgp 65102`, `bgp router-id 10.255.0.12`, `no bgp ebgp-requires-policy`.
   - Neighbor `10.10.2.1` (`remote-as 65000`, `timers 1 3`).
   - Under `address-family ipv4 unicast`: `network 203.0.113.10/32`.
4. **`apply.sh`:**
   - Copies the three configs into `/etc/frr/<ns>/frr.conf` inside the Lima VM and restarts the per-namespace `zebra` and `bgpd` daemons.

## Acceptance Criteria

Running `make check LAB=two-sites-one-service` executes `labs/two-sites-one-service/acceptance/` and verifies:

1. `Test01_BGPSessionsEstablished`: `upstream` reports both `10.10.1.2` (AS `65101`) and `10.10.2.2` (AS `65102`) in `Established` state with `pfxRcd >= 1`.
2. `Test02_AnycastECMPReachableAcrossBothSites`: `upstream`'s kernel routing table (`ip route show 203.0.113.10/32`) has both `10.10.1.2` and `10.10.2.2` as ECMP nexthops, and 24 HTTP probes from `client` to `http://203.0.113.10:8080/` succeed across both `site-a` and `site-b`.
3. `Test03_GracefulWithdrawalAndFailover`: withdrawing `203.0.113.10/32` from `site-a` removes `10.10.1.2` from `upstream`'s FIB and routes 10 consecutive client requests cleanly to `site-b` with zero errors.
4. `Test04_RestoreBothSitesECMP`: re-advertising `203.0.113.10/32` on `site-a` restores both ECMP nexthops on `upstream`.

## Milestones

### Milestone 1: eBGP Peering and Anycast ECMP (120-180 min)
- Run `make up LAB=two-sites-one-service`, author `configs/upstream.conf`, `configs/site-a.conf`, and `configs/site-b.conf`, and apply with `DAYZERO_STATE_DIR=.state/two-sites-one-service work/two-sites-one-service/apply.sh`.
- Inspect BGP state and kernel ECMP routes:
  ```bash
  limactl shell dayzero-two-sites-one-service -- sudo vtysh -N upstream -c "show bgp ipv4 unicast summary"
  limactl shell dayzero-two-sites-one-service -- sudo ip netns exec upstream ip route show 203.0.113.10/32
  ```

### Milestone 2: Graceful Withdrawal, Failover, and Restoration (120-180 min)
- Test live client requests from `client` (`http://203.0.113.10:8080/`) and verify graceful prefix withdrawal and restoration.
- Verify the full suite with `make check LAB=two-sites-one-service`.

## Break It

After all acceptance tests pass, inject these two scenarios against your live Lima VM and record what you observe in `work/two-sites-one-service/NOTES.md`:

1. **Hard link drop vs graceful BGP withdrawal:**
   Bring down `site-a`'s link (`limactl shell dayzero-two-sites-one-service -- sudo ip netns exec site-a ip link set veth-a down`), observe `upstream`'s route table and `client` curls during convergence, then bring the link back up (`ip link set veth-a up`) and verify ECMP recovers.
2. **Disable `bgp bestpath as-path multipath-relax`:**
   Temporarily remove `as-path multipath-relax` on `upstream` (`limactl shell dayzero-two-sites-one-service -- sudo vtysh -N upstream -c "configure terminal" -c "router bgp 65000" -c "no bgp bestpath as-path multipath-relax"`), inspect `ip netns exec upstream ip route show 203.0.113.10/32` to see ECMP collapse to a single nexthop, then re-enable `bgp bestpath as-path multipath-relax`.

## Explain It

Record concise written answers in `work/two-sites-one-service/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Anycast vs DNS failover:** Why does BGP anycast converge faster and more predictably than DNS TTL-based failover during a regional outage?
2. **Why `bgp bestpath as-path multipath-relax` is required:** Why does standard RFC 4271 BGP multipath refuse to install both `site-a` (AS `65101`) and `site-b` (AS `65102`) without `multipath-relax`?
3. **L3 vs L4 ECMP hashing (`fib_multipath_hash_policy`):** What happens to client traffic distribution if `net.ipv4.fib_multipath_hash_policy` is left at Linux's default `0` instead of `1`?
4. **TCP connection reset on ECMP rebalancing:** Why can adding or removing a site in a stateless ECMP group reset in-flight TCP connections, and how do production edge networks prevent it?
5. **What breaks at 10x scale?** At 20 global PoPs with 500 Gbps ingress, how do you combine BGP + BFD, RPKI/ROA filtering, resilient ECMP/Maglev, and health-checked BGP advertisement daemons (such as ExaBGP or Cilium BGP Control Plane)?

### Predict, Try, Explain (`cca`)

Work through both prompts against your live VM before reading any reference notes (reference explanations and official FRR/Cilium documentation links live in `labs/two-sites-one-service/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **External network options and BGP ECMP (`cca/bgp-external-networking/external-network-options`):**
   - *Predict:* If `site-a` (AS `65101`) and `site-b` (AS `65102`) both advertise `203.0.113.10/32` to `upstream` (AS `65000`), which site wins if `bgp bestpath as-path multipath-relax` is turned off?
   - *Try:* Run Break It step 2 and inspect `limactl shell dayzero-two-sites-one-service -- sudo vtysh -N upstream -c "show bgp ipv4 unicast 203.0.113.10/32"`.
   - *Explain:* Why did BGP pick that single path, and how does Cilium BGP Control Plane use this same mechanism to expose Kubernetes `LoadBalancer` Services across multiple nodes without an L2 ARP bottleneck?

2. **Graceful BGP withdrawal vs hard link failure (`cca/bgp-external-networking/external-network-options`):**
   - *Predict:* How does failover latency differ between explicitly withdrawing `203.0.113.10/32` via BGP `UPDATE` vs a silent peer hang when BGP timers are `1 3` (or RFC 4271 default `60 180`)?
   - *Try:* Run Break It step 1 and compare `vtysh -N upstream -c "show bgp ipv4 unicast summary"` during a hard link drop vs a `no network 203.0.113.10/32` withdrawal.
   - *Explain:* Why do production Kubernetes-to-ToR BGP deployments pair BGP with BFD or graceful shutdown (`GRACEFUL_SHUTDOWN` community)?
