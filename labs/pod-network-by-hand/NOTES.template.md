# Lab 4 Notes: Pod Network by Hand (`wren-cni`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/pod-network-by-hand/README.md`.

## Context

- What does the Kubernetes Container Network Interface (CNI) contract expect from a plugin during pod sandbox creation, health checks, and deletion?
- How do Linux network namespaces, veth pairs, and bridges connect pods on the same node?

## Decision

- How did you structure `ADD`, `CHECK`, `DEL`, and `VERSION` in `wren-cni`?
- How did you design file-locked IPAM allocation, release, and idempotency so concurrent pod starts never hand out duplicate IPs?

## Options rejected

- What alternative designs did you consider (for example in-memory IPAM, calling out to an external IPAM binary, non-idempotent `DEL`, or iptables-only routing without a bridge) and why did you reject them?

## Failure modes

- What happens if `ADD` fails halfway through after allocating an IP or creating a veth pair?
- What happens if `DEL` is called twice for the same container, or after the container's netns has already been deleted?
- What happens when the pod subnet is exhausted?

## What I would change at 10x scale

- How does a production CNI like Cilium move beyond Linux bridges and host-local IPAM (multi-node datapaths: VXLAN/Geneve encapsulation vs native routing, cluster-pool IPAM, eBPF tc/socket hooks replacing O(n) iptables)?
- What operational risks arise when migrating a live cluster from an iptables/bridge CNI to an eBPF CNI?
