# Lab 26: Two Clusters, One Network - Notes

## Context

Describe how `east` and `west` are peered with Cilium Cluster Mesh and why Ledger
needs cross-cluster service discovery, failover, BGP advertisement, and egress gateway
controls.

## Decision

Document the global Service annotations (`service.cilium.io/global`,
`service.cilium.io/shared`), BGP Control Plane CRDs, and `CiliumEgressGatewayPolicy`
you configured.

## Options rejected

Compare Cilium Cluster Mesh vs multi-cluster ingress/DNS failover, and native Cilium
BGP Control Plane vs external MetalLB/FRR daemons.

## Failure modes

Record what happened during the Break It exercises (scaling `east`'s `phoenix-payments`
to `0` and observing failover to `west`, inspecting `cilium-dbg status --all-clusters`).

## What I would change at 10x scale

Explain how you would manage Cluster ID allocation, `service.cilium.io/affinity: local`
to avoid cross-region latency on the happy path, and dedicated egress gateway nodes at scale.
