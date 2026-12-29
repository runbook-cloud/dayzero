# Lab 25: Network With Identity

## Situation

Ledger is migrating cluster networking to Cilium eBPF with kube-proxy replacement and
Hubble observability. Currently, any pod in the `phoenix` namespace (including
`phoenix-rogue`) can reach `phoenix-ledger` and send destructive `DELETE /entries` calls.

Your job is to author an identity-based L3/L4 and L7 HTTP `CiliumNetworkPolicy` that
restricts ingress to `phoenix-ledger` so only `phoenix-checkout` can connect on TCP port
`8080`, permits only `GET /healthz` and `POST /entries`, blocks `phoenix-rogue` at L3/L4,
and exposes both `FORWARDED` and `DROPPED` flows in Hubble without injecting any sidecars.

## Build

Start the lab environment and copy the starter workspace:

```bash
make up LAB=network-with-identity
```

Provisioning creates a single-node `kind` `v1.36.4` cluster (`disableDefaultCNI: true`,
`kubeProxyMode: none`) with:
- Cilium `v1.20.6` (`kubeProxyReplacement=true`, Hubble enabled, Envoy L7 proxy enabled)
- Workloads in `phoenix`: `phoenix-ledger` (HTTP on port `8080`), `phoenix-checkout`,
  and `phoenix-rogue`

Edit `work/network-with-identity/manifests/ledger-policy.yaml`:
- Select `app: phoenix-ledger` via `endpointSelector`.
- Allow ingress ONLY from endpoints matching `app: phoenix-checkout`.
- Allow TCP port `8080` with L7 HTTP rules permitting only `GET /healthz` and
  `POST /entries`.

Apply your policy and run the acceptance suite:

```bash
make check LAB=network-with-identity
```

Resource footprint: measured peak `~1019 MiB` container memory on the single-node `kind`
cluster running Cilium `v1.20.6` (`cilium`, `cilium-operator`, `cilium-envoy`), Hubble,
and the three `phoenix` workloads (`docker stats --no-stream` on Apple Silicon macOS with
Colima).

## Acceptance Criteria

`make check LAB=network-with-identity` passes when:
1. Cilium (`cilium-dbg status --brief`) and Hubble (`hubble status`) report healthy inside
   the cluster.
2. `CiliumNetworkPolicy/phoenix-ledger-policy` blocks `phoenix-rogue` -> `phoenix-ledger`
   at L3/L4 while allowing `phoenix-checkout` -> `phoenix-ledger` (`GET /healthz` -> `200`).
3. Cilium L7 HTTP enforcement allows `GET /healthz` (`200`) and `POST /entries` (`200`)
   from `phoenix-checkout` and rejects `DELETE /entries` with `403`.
4. Hubble observes both `FORWARDED` and `DROPPED` flow verdicts in the `phoenix` namespace.

## Milestones

1. **Inspect Cilium identities and endpoints:** Verify each `phoenix` workload received a
   numeric security identity:
   ```bash
   KUBECONFIG=.state/network-with-identity/kubeconfig \
     kubectl -n kube-system exec ds/cilium -- cilium-dbg endpoint list
   ```
2. **Inspect the applied policy:**
   ```bash
   KUBECONFIG=.state/network-with-identity/kubeconfig \
     kubectl -n phoenix get ciliumnetworkpolicy phoenix-ledger-policy -o yaml
   ```
3. **Run the acceptance suite:** `make check LAB=network-with-identity`.

## Break It

### 1. Trigger an L3/L4 drop from `phoenix-rogue` and an L7 `403` from `phoenix-checkout`

```bash
KUBECONFIG=.state/network-with-identity/kubeconfig \
  kubectl -n phoenix exec -c rogue deployment/phoenix-rogue -- \
  python3 -c 'import urllib.request
try:
    print(urllib.request.urlopen("http://phoenix-ledger.phoenix.svc.cluster.local:8080/healthz", timeout=2).status)
except Exception as e:
    print("dropped:", type(e).__name__)'
KUBECONFIG=.state/network-with-identity/kubeconfig \
  kubectl -n phoenix exec -c checkout deployment/phoenix-checkout -- \
  python3 -c 'import urllib.request, urllib.error
req = urllib.request.Request("http://phoenix-ledger.phoenix.svc.cluster.local:8080/entries", method="DELETE")
try:
    print(urllib.request.urlopen(req, timeout=2).status)
except urllib.error.HTTPError as e:
    print("l7-status:", e.code)'
```

### 2. Inspect `FORWARDED` and `DROPPED` flows in Hubble

```bash
KUBECONFIG=.state/network-with-identity/kubeconfig \
  kubectl -n kube-system exec ds/cilium -- \
  hubble observe --server unix:///var/run/cilium/hubble.sock --namespace phoenix --last 20
```

## Explain It

Answer these in `work/network-with-identity/NOTES.md` before finishing:

1. **Predict-Try-Explain (Identity model vs iptables):** Why does Cilium assign pods
   numeric security identities derived from labels instead of matching pod IP addresses
   in `iptables` chains?
2. **Predict-Try-Explain (L3/L4 vs L7 enforcement):** Why does `phoenix-rogue` experience
   a connection timeout (L3/L4 eBPF drop), whereas `phoenix-checkout` sending
   `DELETE /entries` receives an immediate HTTP `403` response?
3. **Predict-Try-Explain (Hubble L7 visibility):** Why does Hubble show HTTP method/path
   details for `phoenix-ledger` once `rules.http` is applied, and what does Hubble record
   when only L3/L4 rules are present?
4. **Predict-Try-Explain (Transparent encryption and sidecarless mesh):** How does Cilium
   WireGuard transparent encryption differ from Istio sidecar mTLS in operational model,
   memory overhead, and L7 capabilities?

When done, tear down the environment:

```bash
make down LAB=network-with-identity
```
