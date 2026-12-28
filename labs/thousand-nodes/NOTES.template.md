# Lab 5 Notes: Scale and Tune a 1,000-Node Control Plane (`thousand-nodes`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/thousand-nodes/README.md`.

## Context

- Why does Ledger test control-plane scaling with KWOK before rolling out a 1,000-node production cluster?
- Which parts of Kubernetes scaling are accurately tested by KWOK, and which parts (real CNI datapath, kubelet CPU/memory, real disk I/O) are simulated?

## Decision

- How did you configure the 1,000 KWOK nodes (labels, taints, capacity), the 200-replica `phoenix-scale` Deployment, API Priority and Fairness (`PriorityLevelConfiguration` + `FlowSchema`), and the control-plane Grafana dashboard?
- What latency difference did you measure between quorum `LIST` (`GET /api/v1/nodes`) and watch-cache `LIST` (`GET /api/v1/nodes?resourceVersion=0`)?

## Options rejected

- What alternative designs did you consider (for example untainted KWOK nodes without isolation, skipping APF guardrails, polling with uncached `LIST` calls, or running real worker VMs on a laptop) and why did you reject them?

## Failure modes

- What happens when a misbehaving controller issues frequent quorum `LIST` calls across 1,000 nodes and 10,000 pods without `resourceVersion=0` or APF limits?
- What happens when `kube-apiserver` hits `max-requests-inflight` or `etcd` WAL fsync latency spikes?
- Why does `kube-proxy` iptables mode degrade on a 1,000-node cluster with thousands of Services compared to eBPF (Cilium)?

## What I would change at 10x scale

- What breaks at 5,000-10,000 nodes (single-cluster etcd 8 GiB limit, watch fan-out memory, scheduler throughput, Service/EndpointSlice churn) and when should Ledger shard into multiple regional clusters instead of scaling one cluster further?
- How would you roll out APF and `kube-apiserver` flag changes across production clusters safely and roll them back if requests are unexpectedly throttled?
