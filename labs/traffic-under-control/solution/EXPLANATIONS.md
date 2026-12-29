# Lab 24: Traffic Under Control - Explanations

## 1. VirtualService route ordering and DestinationRule subsets

`DestinationRule` defines named subsets (`v1`, `v2`) by pod label selector so
`VirtualService` can route traffic to specific versions of `phoenix-checkout`.
Istio evaluates `http` route rules in top-to-bottom order and executes the first match:
- Fault injection (`x-inject-fault: abort`) must precede general routes so test traffic
  receives synthetic `503` responses without affecting normal users.
- Header-based canary routing (`x-canary: true`) routes 100% of opted-in traffic to `v2`.
- The default catch-all route splits remaining traffic 80/20 between `v1` and `v2`.

## 2. Combining retries, timeouts, and outlierDetection

`phoenix-flaky` has one healthy endpoint and one endpoint that always returns `503`.
- `VirtualService` `retries` (`attempts: 3`, `retryOn: 5xx,...`) transparently retries a
  failed attempt on another upstream endpoint within the overall `timeout: 2s` budget.
- `DestinationRule` `outlierDetection` (`consecutive5xxErrors: 1`, `baseEjectionTime: 30s`)
  acts as a passive circuit breaker, ejecting the failing pod from Envoy's load-balancing
  pool so subsequent requests go straight to the healthy pod without paying retry latency.

## 3. ServiceEntry and REGISTRY_ONLY outbound policy

The mesh is configured with `outboundTrafficPolicy.mode=REGISTRY_ONLY` and Istio DNS
capture/auto-allocation (`ISTIO_META_DNS_CAPTURE`, `ISTIO_META_DNS_AUTO_ALLOCATE`).
Any outbound hostname not registered in the mesh is blocked. Adding the `ServiceEntry`
for `partner.ledger.external` (`resolution: DNS`, `location: MESH_EXTERNAL`) registers the
host in Istio's service registry, allocates a virtual IP in the sidecar DNS proxy, and
routes traffic to `partner-api.external-mock.svc.cluster.local:8080`.

## 4. Debugging mesh routing via Envoy admin endpoints

When traffic behaves unexpectedly, operators inspect the live Envoy sidecar configuration
directly via `http://127.0.0.1:15000/clusters` (upstream health and outlier ejection
counts) and `http://127.0.0.1:15000/config_dump` (active routes, subsets, and retry
policies) from inside the pod without requiring external CLI tools.
