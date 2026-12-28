# Lab 3 Notes: Cluster From Scratch (`cluster-from-scratch`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/cluster-from-scratch/README.md`.

## Context

- Why does Ledger run a 3-node HA control plane instead of 1 or 2 control-plane nodes?
- What security and isolation properties must hold across PKI, etcd, and node networking?

## Decision

- How did you structure your PKI hierarchy (cluster CA vs etcd CA, client vs server certificates, SANs, and service-account keys)?
- How did you configure etcd Raft quorum, `kube-apiserver` encryption at rest, leader election for `kube-controller-manager` and `kube-scheduler`, and untainted node scheduling?

## Options rejected

- What alternative designs did you consider (for example a single shared CA for Kubernetes and etcd, external etcd vs stacked etcd, unencrypted Secrets in etcd, or adding a fourth worker VM) and why did you reject them?

## Failure modes

- What happens when 1 of 3 control-plane nodes goes down? What happens when 2 of 3 go down?
- What happens if an API server certificate is missing a node IP or `10.96.0.1` in its SANs, or if the `aescbc` encryption key is lost?
- What happens when `kubelet` uses a different cgroup driver than `containerd`?

## What I would change at 10x scale

- What changes when Ledger moves from one 3-node cluster to hundreds of production clusters (automated cert rotation, KMS v2 envelope encryption, dedicated etcd nodes, external L4 load balancer, immutable OS images, GitOps cluster lifecycle)?
- How would you rotate the cluster CA or the etcd encryption key without downtime?
