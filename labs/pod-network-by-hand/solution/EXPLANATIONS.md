# Reference Explanations: CNI, IPAM, Datapath Models, and eBPF vs iptables

This file answers the **Predict, try, explain** prompts from `labs/pod-network-by-hand/README.md`.

## 1. CNI Contract, Idempotent `DEL`, and IPAM (`cca/architecture/role-in-kubernetes`, `cca/architecture/ipam`)

### Why `DEL` must be idempotent and why IPAM requires locking
- In Kubernetes, the container runtime (`containerd` via `kubelet`) invokes the CNI plugin binary once per pod sandbox lifecycle event (`ADD`, `CHECK`, `DEL`), passing metadata via environment variables (`CNI_COMMAND`, `CNI_CONTAINERID`, `CNI_NETNS`, `CNI_IFNAME`) and network configuration on `stdin`.
- During pod termination or node crash recovery, `kubelet` may retry `DEL` after the pod's network namespace has already been destroyed. If `DEL` treats a missing netns or already-deleted veth as an error, `kubelet` retries forever and leaks the IPAM allocation.
- File-locked IPAM (`flock` on a lock file paired with atomic temp-file rename) guarantees that two concurrent `ADD` calls never allocate the same IPv4 address. In a `/30` subnet (4 total addresses: network `.0`, gateway `.1`, 1 usable pod IP `.2`, broadcast `.3`), failing to release `.2` on `DEL` immediately causes the next pod to fail with subnet exhaustion.
- In production clusters with Cilium, host-local JSON files do not scale cleanly across dynamic node pools, so Cilium provides **Cluster Pool IPAM** (the Cilium operator assigns per-node PodCIDRs on `CiliumNode` CRDs), **Kubernetes Host Scope**, **Multi-Pool**, and cloud-native ENI/VPC IPAM modes.

### Official documentation
- CNI Specification v1.0.0: https://github.com/containernetworking/cni/blob/v1.0.0/SPEC.md
- Cilium IP Address Management (IPAM): https://docs.cilium.io/en/stable/network/concepts/ipam/

## 2. Bridge + veth Datapath vs Production Datapath Models (`cca/architecture/datapath-models`, `cnpe/architecture-infra/networking-storage-compute`)

### What happens to packets across `veth` and `wren0`
- A `veth` pair acts like a virtual Ethernet cable spanning two Linux network namespaces: frames transmitted out of `eth0` inside `pod-a`'s netns emerge on `veth-<hash>` in the host namespace, which is enslaved to the L2 Linux bridge `wren0`.
- When `pod-a` (`10.244.10.2`) pings `pod-b` (`10.244.10.3`) on the same node, the bridge forwards the L2 Ethernet frame directly between the two veth ports without L3 routing. When `pod-a` pings an address outside `10.244.10.0/24`, it sends the frame to its default gateway (`10.244.10.1` on `wren0`), and the host kernel routes it using `net.ipv4.ip_forward=1`.
- Across multiple nodes, production CNIs choose between:
  - **Encapsulation (VXLAN/Geneve overlay):** wraps pod packets in UDP tunnels between nodes so the underlay network needs no knowledge of pod CIDRs (slight MTU and CPU overhead).
  - **Native Routing (direct/BGP):** advertises pod CIDRs directly into the underlay network (for example via BGP in Cilium or FRR), avoiding encapsulation overhead at the cost of underlay route table integration.

### Official documentation
- Cilium Routing and Datapath Models (Encapsulation vs Native Routing): https://docs.cilium.io/en/stable/network/concepts/routing/

## 3. eBPF vs iptables in Kubernetes Networking (`cca/ebpf/role-in-cilium`, `cca/ebpf/ebpf-vs-iptables`)

### Why Cilium replaces kube-proxy iptables chains with eBPF
- Traditional `kube-proxy` iptables mode inserts linear chains of rules for every Kubernetes Service and Endpoint. Packet lookup scales as `O(n)` with rule count, and updating a single Service requires rewriting large rule tables via `iptables-restore`.
- Cilium attaches verified eBPF programs directly to Linux kernel hooks (`tc` ingress/egress on veth/NIC interfaces and socket-level `cgroup` hooks for `connect`/`sendmsg`) backed by kernel hash maps (`BPF_MAP_TYPE_HASH`), achieving `O(1)` service load-balancing and identity-based network policy enforcement without traversing iptables chains or even the host TCP/IP bridge stack for local pod-to-pod traffic.

### Official documentation
- Cilium eBPF Datapath Architecture: https://docs.cilium.io/en/stable/network/ebpf/intro/
- Cilium Kube-Proxy Replacement: https://docs.cilium.io/en/stable/network/kubernetes/kubeproxy-free/
