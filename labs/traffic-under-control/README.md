# Lab 24: Traffic Under Control

## Situation

Ledger is rolling out `phoenix-checkout` `v2` alongside `v1`, hardening calls to an
unreliable downstream (`phoenix-flaky`, where one replica consistently returns `503`),
and locking down outbound mesh egress with `REGISTRY_ONLY` so only explicitly registered
external partners (`partner.ledger.external`) are reachable.

Your job is to configure Istio `DestinationRule`, `VirtualService`, and `ServiceEntry`
resources in `phoenix` to deliver header-based canary routing, 80/20 weighted traffic
shifting, synthetic fault injection, automatic retries with outlier-detection circuit
breaking, and controlled external service access.

## Build

Start the lab environment and copy the starter workspace:

```bash
make up LAB=traffic-under-control
```

Provisioning creates a single-node `kind` cluster with:
- Istio `1.32.2` (`base` + `istiod` Helm charts with `outboundTrafficPolicy.mode=REGISTRY_ONLY`
  and sidecar DNS capture + auto-allocation enabled)
- Meshed namespace `phoenix` running `phoenix-checkout-v1`, `phoenix-checkout-v2`,
  `phoenix-flaky-ok`, `phoenix-flaky-bad` (returns `503`), and `phoenix-caller`
- Unmeshed namespace `external-mock` running `partner-api` (`partner-api.external-mock.svc.cluster.local:8080`)

Complete the manifests in `work/traffic-under-control/manifests/`:
1. `checkout-routing.yaml`:
   - `DestinationRule/phoenix-checkout` with subsets `v1` (`version: v1`) and `v2` (`version: v2`).
   - `VirtualService/phoenix-checkout` with three ordered routes:
     1. Header `x-inject-fault: abort` -> 100% HTTP `503` fault abort.
     2. Header `x-canary: true` -> 100% to subset `v2`.
     3. Default route -> 80% to subset `v1` and 20% to subset `v2`.
2. `flaky-resilience.yaml`:
   - `DestinationRule/phoenix-flaky` with `outlierDetection` (`consecutive5xxErrors: 1`,
     `interval: 5s`, `baseEjectionTime: 30s`, `maxEjectionPercent: 100`).
   - `VirtualService/phoenix-flaky` with `timeout: 2s` and `retries` (`attempts: 3`,
     `perTryTimeout: 1s`, `retryOn: 5xx,connect-failure,refused-stream`).
3. `service-entry.yaml`:
   - `ServiceEntry/partner-ledger-external` registering `partner.ledger.external` on HTTP
     port `8080` (`location: MESH_EXTERNAL`, `resolution: DNS`) pointing to endpoint
     `partner-api.external-mock.svc.cluster.local`.

Apply your manifests and run the acceptance suite:

```bash
make check LAB=traffic-under-control
```

Resource footprint: measured peak `~1.04 GiB` container memory on the single-node `kind`
cluster running Istio `1.32.2` (`istiod`), five meshed `phoenix` workloads with injected
`istio-proxy` sidecars, and `external-mock/partner-api` (`docker stats --no-stream` on
Apple Silicon macOS with Colima).

## Acceptance Criteria

`make check LAB=traffic-under-control` passes when:
1. Header `x-canary: true` routes 100% of requests to `phoenix-checkout` `v2`, and
   unmarked requests split approximately 80/20 between `v1` and `v2`.
2. Header `x-inject-fault: abort` returns synthetic HTTP `503` responses without
   impacting normal traffic.
3. Calls to `phoenix-flaky` succeed 15/15 times despite `phoenix-flaky-bad` returning
   `503` on every request, backed by `VirtualService` retries + timeout and
   `DestinationRule` `outlierDetection`.
4. `phoenix-caller` reaches `http://partner.ledger.external:8080/` (`200`,
   `ledger-clearing`) through the `ServiceEntry` while `REGISTRY_ONLY` blocks
   unregistered external hosts.

## Milestones

1. **Inspect active traffic resources:** Confirm your CRDs are accepted in `phoenix`:
   ```bash
   KUBECONFIG=.state/traffic-under-control/kubeconfig \
     kubectl -n phoenix get destinationrule,virtualservice,serviceentry
   ```
2. **Verify Envoy cluster stats and outlier ejection:** Query the Envoy admin port inside
   `phoenix-caller`:
   ```bash
   KUBECONFIG=.state/traffic-under-control/kubeconfig \
     kubectl -n phoenix exec -c caller deployment/phoenix-caller -- \
     python3 -c 'import urllib.request; text = urllib.request.urlopen("http://127.0.0.1:15000/clusters").read().decode(); print("\n".join(l for l in text.splitlines() if "phoenix-flaky" in l)[:1200])'
   ```
3. **Run the acceptance suite:** `make check LAB=traffic-under-control`.

## Break It

### 1. Trigger synthetic fault injection and header canary routing

Send one request with `x-canary: true` (`200`, `v2`) and one with `x-inject-fault: abort` (`503`):

```bash
KUBECONFIG=.state/traffic-under-control/kubeconfig \
  kubectl -n phoenix exec -c caller deployment/phoenix-caller -- \
  python3 -c 'import urllib.request
req = urllib.request.Request("http://phoenix-checkout.phoenix.svc.cluster.local:8080/", headers={"x-canary": "true"})
print(urllib.request.urlopen(req, timeout=3).read().decode())'
KUBECONFIG=.state/traffic-under-control/kubeconfig \
  kubectl -n phoenix exec -c caller deployment/phoenix-caller -- \
  python3 -c 'import urllib.request, urllib.error
req = urllib.request.Request("http://phoenix-checkout.phoenix.svc.cluster.local:8080/", headers={"x-inject-fault": "abort"})
try:
    print(urllib.request.urlopen(req, timeout=3).status)
except urllib.error.HTTPError as e:
    print(e.code)'
```

### 2. Verify REGISTRY_ONLY blocks unregistered external hosts

Call `http://partner.ledger.external:8080/` (`200`) vs an unregistered host (`blocked`):

```bash
KUBECONFIG=.state/traffic-under-control/kubeconfig \
  kubectl -n phoenix exec -c caller deployment/phoenix-caller -- \
  python3 -c 'import urllib.request; print(urllib.request.urlopen("http://partner.ledger.external:8080/", timeout=3).read().decode())'
KUBECONFIG=.state/traffic-under-control/kubeconfig \
  kubectl -n phoenix exec -c caller deployment/phoenix-caller -- \
  python3 -c 'import urllib.request
try:
    print(urllib.request.urlopen("http://unregistered.ledger.external:8080/", timeout=3).status)
except Exception as e:
    print("blocked:", type(e).__name__)'
```

## Explain It

Answer these in `work/traffic-under-control/NOTES.md` before finishing:

1. **Predict-Try-Explain (Route ordering):** If you place the default 80/20 route BEFORE
   the `x-canary: true` and `x-inject-fault: abort` routes in `VirtualService`, what
   happens to canary and fault-injection requests? Why?
2. **Predict-Try-Explain (Retries vs OutlierDetection):** Why is configuring `retries`
   alone without `outlierDetection` suboptimal when one backend pod is permanently
   returning `503`? How do the two mechanisms complement each other?
3. **Predict-Try-Explain (ServiceEntry and REGISTRY_ONLY):** What happens to outbound
   traffic to an unknown host when `outboundTrafficPolicy.mode` is `ALLOW_ANY` vs
   `REGISTRY_ONLY`, and why are `ISTIO_META_DNS_CAPTURE` and `ISTIO_META_DNS_AUTO_ALLOCATE`
   needed for non-existent DNS names like `partner.ledger.external`?
4. **Predict-Try-Explain (Gateway API vs Istio VirtualService):** How do Kubernetes Gateway
   API `HTTPRoute` resources map to Istio `VirtualService` traffic shifting and header
   matching, and when would Ledger choose Gateway API over Istio-specific CRDs?

When done, tear down the environment:

```bash
make down LAB=traffic-under-control
```
