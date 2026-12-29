# Lab 25: Network With Identity - Notes

## Context

Describe how `phoenix-ledger`, `phoenix-checkout`, and `phoenix-rogue` communicate
before and after Cilium identity-based L3/L4 and L7 HTTP policies are enforced.

## Decision

Document the `CiliumNetworkPolicy` rules you wrote and how Cilium maps pod labels
to numeric eBPF security identities.

## Options rejected

Compare Kubernetes `NetworkPolicy` vs `CiliumNetworkPolicy`, and eBPF datapath
forwarding vs legacy `iptables` kube-proxy chains.

## Failure modes

Record what happened during the Break It exercises (L3/L4 drop from `phoenix-rogue`,
L7 `403` denial on `DELETE /entries` from `phoenix-checkout`, Hubble `DROPPED` and
`FORWARDED` flow verdicts).

## What I would change at 10x scale

Explain how you would roll out WireGuard transparent encryption, Hubble Relay +
metrics export, and default-deny `CiliumClusterwideNetworkPolicy` across clusters.
