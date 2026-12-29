# Lab 26: Two Clusters, One Network - Explanations

## 1. Cilium Cluster Mesh architecture

Cilium Cluster Mesh connects multiple Kubernetes clusters (`east` ID 1 and `west` ID 2)
into a single flat eBPF datapath. Each cluster runs `clustermesh-apiserver` (exposed via
NodePort `32379` with mTLS backed by a shared Cilium CA) that synchronizes pod identities,
endpoints, and global service backends across clusters. Non-overlapping pod CIDRs
(`10.241.0.0/16` vs `10.242.0.0/16`) allow Cilium agents to route cross-cluster traffic
directly over the VXLAN tunnel without NAT or external load balancers.

## 2. Global services and automatic cross-cluster failover

Annotating `Service/phoenix-payments` in both clusters with `service.cilium.io/global: "true"`
and `service.cilium.io/shared: "true"` tells Cilium to merge remote backends into the
local eBPF service load-balancing table (`cilium-dbg service list`). When `phoenix-caller`
in `east` calls `phoenix-payments.phoenix.svc.cluster.local:8080`, traffic balances across
both `east` and `west` pods. If `east`'s local deployment scales to `0`, eBPF seamlessly
routes 100% of requests to `west` with zero DNS TTL delay.

## 3. Cilium BGP Control Plane v2

Cilium's native BGP Control Plane separates configuration into three composable CRDs:
- `CiliumBGPClusterConfig`: selects nodes and defines BGP instances (`localASN: 64512`)
  and top-of-rack peers (`peerASN: 64500`, `peerAddress: 192.0.2.1`).
- `CiliumBGPPeerConfig`: configures timers and address families (`ipv4/unicast`).
- `CiliumBGPAdvertisement`: declares what routes to advertise (`PodCIDR`, `Service`, or
  `CiliumPodIPPool`).

## 4. CiliumEgressGatewayPolicy

`CiliumEgressGatewayPolicy` routes matching outbound traffic (`phoenix-caller` ->
`203.0.113.0/24`) through a designated gateway node and SNATs it with that node's egress
IP, giving external firewalls a predictable source IP without running a separate NAT box.
