# Lab 26: Two Clusters, One Network

## Situation

Ledger operates `phoenix-payments` in two regional Kubernetes clusters (`east` and `west`)
running Cilium eBPF networking. Today each cluster's `phoenix-payments` Service is local
only: if `east` loses its local `phoenix-payments` pods, callers in `east` fail even
though `west` is healthy. Platform engineering also needs declarative Cilium BGP Control
Plane peering and an Egress Gateway policy on `east` for external partner CIDRs.

Your job is to federate `phoenix-payments` across the pre-peered Cilium Cluster Mesh and
configure Cilium BGP Control Plane v2 and `CiliumEgressGatewayPolicy` on `east`.

## Build

Start the two-cluster environment and copy the starter workspace:

```bash
make up LAB=two-clusters-one-network
```

Provisioning creates two single-node `kind` `v1.36.4` clusters (`disableDefaultCNI: true`,
`kubeProxyMode: none`) with non-overlapping CIDRs and a shared Cilium CA:
- `east` (`10.241.0.0/16` pods, `10.96.0.0/16` services, kubeconfig `.state/two-clusters-one-network/kubeconfig`)
- `west` (`10.242.0.0/16` pods, `10.97.0.0/16` services, kubeconfig `.state/two-clusters-one-network/west.kubeconfig`)
- Cilium `v1.20.6` Cluster Mesh (`clustermesh-apiserver` on NodePort `32379`), BGP Control
  Plane, and Egress Gateway enabled on both clusters
- `phoenix-payments` and `phoenix-caller` Deployments in namespace `phoenix` on both clusters

Complete the manifests in `work/two-clusters-one-network/manifests/`:
1. `east-global-service.yaml` and `west-global-service.yaml`: annotate
   `Service/phoenix-payments` in `phoenix` with `service.cilium.io/global: "true"` and
   `service.cilium.io/shared: "true"` on both clusters.
2. `east-bgp-and-egress.yaml` (applied to `east`):
   - `CiliumBGPAdvertisement/phoenix-pod-cidr-adv` (label `bgp: phoenix`, `advertisementType: PodCIDR`)
   - `CiliumBGPPeerConfig/phoenix-tor-peer` (`ipv4`/`unicast` matching `bgp: phoenix`)
   - `CiliumBGPClusterConfig/phoenix-bgp-east` (`localASN: 64512`, peer `peerASN: 64500`, `peerAddress: 192.0.2.1`)
   - `CiliumEgressGatewayPolicy/phoenix-egress-east` selecting `app: phoenix-caller` in
     `phoenix` for `destinationCIDRs: ["203.0.113.0/24"]`

Apply your manifests and run the acceptance suite:

```bash
make check LAB=two-clusters-one-network
```

Resource footprint: measured peak `~2.16 GiB` combined container memory (`1.08 GiB` on
`east` + `1.08 GiB` on `west`) across both single-node `kind` clusters running Cilium
`v1.20.6`, `clustermesh-apiserver`, BGP Control Plane, Egress Gateway, and `phoenix`
workloads (`docker stats --no-stream` on Apple Silicon macOS with Colima).

## Acceptance Criteria

`make check LAB=two-clusters-one-network` passes when:
1. `cilium-dbg status --all-clusters` reports `west: ready` on `east` and `east: ready` on `west`.
2. `Service/phoenix-payments` in both clusters carries `service.cilium.io/global=true` and
   `service.cilium.io/shared=true`, and calls from `east`'s `phoenix-caller` reach both
   `east` and `west` backends.
3. Scaling `east`'s `phoenix-payments` Deployment to `0` fails over 10/10 requests from
   `east` to `west` seamlessly.
4. `CiliumBGPClusterConfig/phoenix-bgp-east`, `CiliumBGPPeerConfig/phoenix-tor-peer`,
   `CiliumBGPAdvertisement/phoenix-pod-cidr-adv`, and
   `CiliumEgressGatewayPolicy/phoenix-egress-east` are present and valid on `east`.

## Milestones

1. **Check Cluster Mesh status on both clusters:**
   ```bash
   KUBECONFIG=.state/two-clusters-one-network/kubeconfig \
     kubectl -n kube-system exec ds/cilium -- cilium-dbg status --all-clusters
   KUBECONFIG=.state/two-clusters-one-network/west.kubeconfig \
     kubectl -n kube-system exec ds/cilium -- cilium-dbg status --all-clusters
   ```
2. **Inspect global service backends in eBPF:**
   ```bash
   KUBECONFIG=.state/two-clusters-one-network/kubeconfig \
     kubectl -n kube-system exec ds/cilium -- cilium-dbg service list
   ```
3. **Run the acceptance suite:** `make check LAB=two-clusters-one-network`.

## Break It

### 1. Simulate a regional outage in `east` and observe automatic failover to `west`

Scale `east`'s `phoenix-payments` to `0`, call `phoenix-payments` from `east`'s
`phoenix-caller` (served by `west`), then restore `east` to `1`:

```bash
KUBECONFIG=.state/two-clusters-one-network/kubeconfig \
  kubectl -n phoenix scale deployment/phoenix-payments --replicas=0
sleep 3
KUBECONFIG=.state/two-clusters-one-network/kubeconfig \
  kubectl -n phoenix exec -c caller deployment/phoenix-caller -- \
  python3 -c 'import urllib.request; print(urllib.request.urlopen("http://phoenix-payments.phoenix.svc.cluster.local:8080/", timeout=3).read().decode())'
KUBECONFIG=.state/two-clusters-one-network/kubeconfig \
  kubectl -n phoenix scale deployment/phoenix-payments --replicas=1
```

### 2. Inspect BGP and Egress Gateway policies on `east`

```bash
KUBECONFIG=.state/two-clusters-one-network/kubeconfig \
  kubectl get ciliumbgpclusterconfig,ciliumbgppeerconfig,ciliumbgpadvertisement,ciliumegressgatewaypolicy
```

## Explain It

Answer these in `work/two-clusters-one-network/NOTES.md` before finishing:

1. **Predict-Try-Explain (Non-overlapping CIDRs and shared CA):** Why does Cilium Cluster
   Mesh require unique Cluster IDs, non-overlapping Pod CIDRs, and a shared CA across
   peered clusters?
2. **Predict-Try-Explain (Global vs Local affinity):** What happens when you add
   `service.cilium.io/affinity: local` to a global Service, and why is that preferred in
   multi-region production deployments?
3. **Predict-Try-Explain (BGP Control Plane):** How do `CiliumBGPClusterConfig`,
   `CiliumBGPPeerConfig`, and `CiliumBGPAdvertisement` work together to advertise Pod
   CIDRs and LoadBalancer IPs to top-of-rack routers?
4. **Predict-Try-Explain (Egress Gateway):** Why does `CiliumEgressGatewayPolicy` require
   `bpf.masquerade=true`, and what problem does it solve for regulated external partners?

When done, tear down both clusters:

```bash
make down LAB=two-clusters-one-network
```
