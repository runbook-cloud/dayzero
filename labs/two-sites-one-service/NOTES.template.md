# Lab 11 Notes: Route an Anycast Service Across Two Sites with BGP and FRR

## Context

- Goal: serve `phoenix-gateway` behind a single global anycast VIP (`203.0.113.10/32`) advertised from `site-a` (AS `65101`) and `site-b` (AS `65102`) to `upstream` (AS `65000`) with ECMP and fast failover.
- Topology and constraints observed:

## Decision

- BGP peering, `bgp bestpath as-path multipath-relax`, `maximum-paths 2`, and `timers 1 3` configuration choices:
- L4 ECMP hashing (`net.ipv4.fib_multipath_hash_policy=1`) and per-namespace FRR daemon layout:

## Options rejected

- DNS TTL-based failover instead of BGP anycast:
- Single-path eBGP without `as-path multipath-relax` or L2 ARP-based VIPs:

## Failure modes

- Break It #1 (hard link drop on `veth-a` vs graceful `no network 203.0.113.10/32` withdrawal):
- Break It #2 (disabling `bgp bestpath as-path multipath-relax` and observing ECMP collapse to one nexthop):
- Predict, Try, Explain (`cca/bgp-external-networking/external-network-options`) observations:
- TCP connection reset risks on stateless ECMP rebalancing:

## What I would change at 10x scale

- Scaling to 20 global PoPs and 500 Gbps ingress (BGP + BFD, RPKI/ROA filtering, graceful shutdown community, consistent-hashing Maglev/Katran L4 balancers, health-checked BGP advertisement via ExaBGP or Cilium BGP Control Plane):
