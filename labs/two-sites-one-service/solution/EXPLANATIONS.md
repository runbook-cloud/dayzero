# Lab 11 Reference Explanations: Route an Anycast Service Across Two Sites with BGP and FRR

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/two-sites-one-service/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. External network options and BGP ECMP (`cca/bgp-external-networking/external-network-options`)

- **Why `bgp bestpath as-path multipath-relax` is mandatory here:**
  Standard RFC 4271 BGP multipath only installs equal-cost paths when their `AS_PATH` attributes are identical. Because `site-a` advertises `203.0.113.10/32` from AS `65101` and `site-b` advertises it from AS `65102`, the two paths have the same AS-path length (1) but different AS numbers. Without `bgp bestpath as-path multipath-relax`, `upstream` picks a single tie-broken winner (lowest router ID, `10.255.0.11` -> `site-a`) and installs only one nexthop in the Linux FIB. Enabling both `bgp bestpath as-path multipath-relax` and `maximum-paths 2` allows FRR to install both `10.10.1.2` and `10.10.2.2` as ECMP nexthops.
- **L3 vs L4 ECMP hashing (`net.ipv4.fib_multipath_hash_policy=1`):**
  Linux defaults to `fib_multipath_hash_policy=0` (L3 hash over source IP and destination IP). With a single client IP (`10.10.0.2`) talking to a single anycast VIP (`203.0.113.10`), L3 hashing pins every connection to one nexthop. Setting `fib_multipath_hash_policy=1` hashes the L4 5-tuple (src IP, dst IP, protocol, src port, dst port), so distinct client TCP connections distribute across both `site-a` and `site-b`.
- **Kubernetes external networking options (CCA mapping):**
  In Kubernetes/Cilium clusters, BGP Control Plane advertises `LoadBalancer` Service IPs or Pod CIDRs directly to Top-of-Rack routers (like FRR here) for true L3 ECMP without a single-node L2 bottleneck. By contrast, L2 Announcements (ARP/NDP) elect one node per Service IP (no multi-node ECMP), and `NodePort` requires an external load balancer or DNS layer in front of node IPs.
- **Official references:**
  - FRR BGP Multipath: https://docs.frrouting.org/en/latest/bgp.html
  - Cilium BGP Control Plane: https://docs.cilium.io/en/stable/network/bgp-control-plane/

### 2. Graceful BGP withdrawal vs hard link failure (`cca/bgp-external-networking/external-network-options`)

- **Graceful withdrawal (`no network 203.0.113.10/32`):**
  `site-a` immediately sends a BGP `UPDATE` message containing `203.0.113.10/32` in the Withdrawn Routes field. `upstream` removes `10.10.1.2` from the ECMP nexthop group in milliseconds and forwards all new flows to `10.10.2.2` (`site-b`) with zero packet loss.
- **Hard link failure (`ip link set veth-a down`):**
  If a peer crashes silently without sending a BGP `NOTIFICATION` or `UPDATE` withdrawal, `upstream` continues hashing ~50% of traffic into the dead link until either the interface link-down event (`fast-external-failover`) or the BGP hold timer (3 seconds here, 90-180 seconds by default in RFC 4271) expires. In production networks, operators pair BGP with Bidirectional Forwarding Detection (BFD) for sub-second (~150-300 ms) dead-peer detection.
- **TCP connection safety during ECMP changes:**
  Because Linux ECMP uses stateless modulo hashing over the nexthop list, adding or removing a site changes the bucket mapping for existing long-lived TCP connections, potentially sending mid-stream packets to the other site (which responds with TCP `RST`). Production anycast stacks solve this with consistent-hashing L4 load balancers (Maglev/Katran) behind the BGP edge routers, or resilient-hash nexthop groups (`nexthop group ... type resilient`).
