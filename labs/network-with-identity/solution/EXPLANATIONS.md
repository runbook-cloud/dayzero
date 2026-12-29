# Lab 25: Network With Identity - Explanations

## 1. Cilium eBPF identity security model vs IP-based iptables

Traditional Kubernetes `NetworkPolicy` implementations translate label selectors into
per-pod IP lists inside linear `iptables` chains, requiring rule rewrites every time pods
churn. Cilium assigns each unique set of security-relevant pod labels a numeric security
identity (stored in `CiliumIdentity` CRDs) and carries that identity in eBPF maps and
encapsulated packet headers. Policy enforcement happens via O(1) eBPF hash-map lookups
independent of pod IP addresses.

## 2. L3/L4 and L7 enforcement in CiliumNetworkPolicy

Applying `CiliumNetworkPolicy/phoenix-ledger-policy` with an `ingress` section enables
default-deny ingress for pods matching `app: phoenix-ledger`:
- **L3/L4 identity check (eBPF):** Packets from `phoenix-rogue` carry a security identity
  not matched by `fromEndpoints: [{ matchLabels: { app: phoenix-checkout } }]` and are
  dropped directly in the kernel datapath before reaching the pod socket.
- **L7 HTTP check (Envoy):** Allowed TCP/8080 flows from `phoenix-checkout` are
  transparently redirected by eBPF to Cilium's node-local Envoy proxy (`cilium-envoy`),
  which enforces `GET /healthz` and `POST /entries` and returns HTTP `403` for
  `DELETE /entries` without injecting any sidecar into the pod.

## 3. Hubble flow observability and L7 visibility

Hubble reads eBPF perf/ring-buffer events directly from the Cilium agent via
`unix:///var/run/cilium/hubble.sock`. Every drop and forward event carries source/destination
identities, pod names, and verdicts (`FORWARDED`, `DROPPED`). Because `phoenix-ledger-policy`
includes `rules.http`, Cilium automatically enables L7 HTTP visibility in Hubble for
`phoenix-ledger`, recording HTTP methods, paths, and status codes alongside L3/L4 flows.

## 4. Transparent encryption (WireGuard) and sidecarless trade-offs

In multi-node clusters, Cilium can enable node-to-node transparent WireGuard encryption
(`encryption.enabled=true`, `encryption.type=wireguard`) at the kernel layer so pod-to-pod
traffic is encrypted without per-pod TLS sidecars. Compared to sidecar meshes (Istio
sidecar mode), Cilium's node-level eBPF + shared `cilium-envoy` model lowers per-pod
memory overhead while trading per-pod blast-radius isolation for shared node proxies.
