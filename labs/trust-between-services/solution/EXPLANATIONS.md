# Lab 23: Trust Between Services - Explanations

## 1. Istio installation via Helm and canary revision upgrades

Installing Istio with the `base` (CRDs) and `istiod` Helm charts keeps the control plane
declarative and reproducible without requiring `istioctl`. For zero-downtime control plane
upgrades, Istio supports canary revisions: install a second `istiod` release with
`--set revision=1-32-2`, relabel workloads or namespaces with
`istio.io/rev=1-32-2`, restart pods to attach sidecars to the new control plane, verify
traffic health, and then uninstall the old revision.

## 2. Sidecar mode vs Ambient mode

In sidecar mode (used here), `istiod` injects an Envoy `istio-proxy` container into each
pod in namespaces labeled `istio-injection=enabled`. Each sidecar handles both L4 mTLS
and L7 HTTP policy enforcement (`RequestAuthentication`, `AuthorizationPolicy`).

In Istio Ambient mode, L4 mTLS and L4 authorization move to a per-node `ztunnel` DaemonSet
(sidecarless), while L7 features (JWT validation, HTTP method/path `AuthorizationPolicy`,
traffic splitting) are handled by optional per-namespace or per-service Envoy waypoint
proxies provisioned through the Kubernetes Gateway API.

## 3. PeerAuthentication STRICT mTLS and DestinationRule

`PeerAuthentication` (`default` in `phoenix`) sets server-side `mtls.mode: STRICT`, so
Envoy rejects any plaintext connection (such as `unmeshed-probe`). `DestinationRule`
(`phoenix-payments`) sets client-side `trafficPolicy.tls.mode: ISTIO_MUTUAL` so meshed
callers originate mTLS using SPIFFE X.509 workload certificates minted by `istiod`.
During migration from unmeshed to meshed workloads, teams start in `PERMISSIVE` mode,
verify all callers have sidecars, and then switch to `STRICT`.

## 4. RequestAuthentication vs AuthorizationPolicy

`RequestAuthentication` validates the cryptographic signature and `iss`/`exp` claims of
any presented JWT against `jwksUri`. By itself, it rejects invalid tokens (`401`) while
still allowing requests with no token at all. Pairing it with an `AuthorizationPolicy`
that requires `requestPrincipals: ["https://auth.ledger.example/*"]` closes that gap:
requests without a valid JWT are rejected with `403`, requests with an invalid JWT are
rejected with `401`, and requests from unauthorized SPIFFE identities (`phoenix-viewer`)
or disallowed HTTP methods (`DELETE /charges`) are rejected with `403`.
