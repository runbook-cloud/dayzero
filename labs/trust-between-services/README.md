# Lab 23: Trust Between Services

## Situation

Ledger's `phoenix-payments` service currently accepts unencrypted HTTP requests from any
pod in the cluster, regardless of workload identity or end-user token. A security review
flagged two gaps: unmeshed pods outside the `phoenix` namespace can call `phoenix-payments`
in plaintext, and any meshed service can invoke `DELETE /charges` without a valid signed
JWT or authorized ServiceAccount identity.

Your job is to enforce zero-trust service-to-service communication in `phoenix` using
Istio `PeerAuthentication`, `DestinationRule`, `RequestAuthentication`, and
`AuthorizationPolicy`.

## Build

Start the lab environment and copy the starter workspace:

```bash
make up LAB=trust-between-services
```

Provisioning creates a single-node `kind` cluster with:
- Istio `1.32.2` (`base` + `istiod` Helm charts in `istio-system`)
- Meshed namespace `phoenix` (`istio-injection=enabled`) running `phoenix-payments`,
  `phoenix-api`, and `phoenix-viewer` (each with a dedicated ServiceAccount and injected
  `istio-proxy` sidecar)
- Unmeshed namespace `unmeshed` running `unmeshed-probe` and `jwks-server` serving the
  public JWKS at `http://jwks-server.unmeshed.svc.cluster.local:8080/jwks.json`
- Ephemeral test tokens in `.state/trust-between-services/valid.jwt` and `invalid.jwt`

Complete the manifests in `work/trust-between-services/manifests/`:
1. `peer-auth.yaml`: set `PeerAuthentication/default` in `phoenix` to `mtls.mode: STRICT`.
2. `destination-rule.yaml`: set `DestinationRule/phoenix-payments` in `phoenix` to
   `trafficPolicy.tls.mode: ISTIO_MUTUAL` for `phoenix-payments.phoenix.svc.cluster.local`.
3. `request-auth.yaml`: create `RequestAuthentication/phoenix-payments-jwt` in `phoenix`
   targeting `app: phoenix-payments` with issuer `https://auth.ledger.example` and
   `jwksUri: http://jwks-server.unmeshed.svc.cluster.local:8080/jwks.json`.
4. `authz-policy.yaml`: create `AuthorizationPolicy/phoenix-payments-allow` in `phoenix`
   targeting `app: phoenix-payments` (`action: ALLOW`) that:
   - Allows `GET` and `POST` on `/charges` ONLY from SPIFFE principal
     `cluster.local/ns/phoenix/sa/phoenix-api` with `requestPrincipals` matching
     `https://auth.ledger.example/*`.
   - Allows `GET` on `/healthz` for health checks.

Apply your manifests and run the acceptance suite:

```bash
make check LAB=trust-between-services
```

Resource footprint: measured peak `~958 MiB` container memory on the single-node `kind`
cluster running Istio `1.32.2` (`istiod`), three meshed `phoenix` workloads with injected
`istio-proxy` sidecars, `unmeshed-probe`, and `jwks-server` (`docker stats --no-stream`
on Apple Silicon macOS with Colima).

## Acceptance Criteria

`make check LAB=trust-between-services` passes when:
1. `istiod` is ready, `phoenix` has `istio-injection=enabled`, and `phoenix-payments`,
   `phoenix-api`, and `phoenix-viewer` all run an injected `istio-proxy` sidecar.
2. `PeerAuthentication/default` enforces `STRICT` mTLS and `DestinationRule/phoenix-payments`
   enforces `ISTIO_MUTUAL`: plaintext calls from `unmeshed-probe` fail while meshed
   `phoenix-api` calls to `/healthz` return `200`.
3. `RequestAuthentication` and `AuthorizationPolicy` enforce L7 zero-trust on `/charges`:
   - `phoenix-api` without a JWT -> `403`
   - `phoenix-api` with an invalid JWT -> `401`
   - `phoenix-viewer` with a valid JWT -> `403`
   - `phoenix-api` `DELETE /charges` with a valid JWT -> `403`
   - `phoenix-api` `GET /charges` and `POST /charges` with a valid JWT -> `200`

## Milestones

1. **Verify sidecar injection:** Confirm every pod in `phoenix` runs `2/2` containers:
   ```bash
   KUBECONFIG=.state/trust-between-services/kubeconfig \
     kubectl -n phoenix get pods
   ```
2. **Verify Istio security policies:** Inspect the applied CRDs in `phoenix`:
   ```bash
   KUBECONFIG=.state/trust-between-services/kubeconfig \
     kubectl -n phoenix get peerauthentication,destinationrule,requestauthentication,authorizationpolicy
   ```
3. **Verify mTLS and JWT enforcement:** Run `make check LAB=trust-between-services`.

## Break It

### 1. Prove STRICT mTLS blocks plaintext from an unmeshed pod

Run an HTTP request from `unmeshed-probe` to `phoenix-payments` and observe the
connection reset:

```bash
KUBECONFIG=.state/trust-between-services/kubeconfig \
  kubectl -n unmeshed exec deployment/unmeshed-probe -- \
  python3 -c 'import urllib.request; print(urllib.request.urlopen("http://phoenix-payments.phoenix.svc.cluster.local:8080/healthz", timeout=3).status)'
```

### 2. Test JWT and SPIFFE principal rejection from meshed pods

Call `/charges` from `phoenix-api` without a token (`403`) and with a valid token (`200`):

```bash
KUBECONFIG=.state/trust-between-services/kubeconfig \
  kubectl -n phoenix exec -c api deployment/phoenix-api -- \
  python3 -c 'import urllib.request, urllib.error
try:
    print(urllib.request.urlopen("http://phoenix-payments.phoenix.svc.cluster.local:8080/charges", timeout=3).status)
except urllib.error.HTTPError as e:
    print(e.code)'
TOKEN="$(cat .state/trust-between-services/valid.jwt)"
KUBECONFIG=.state/trust-between-services/kubeconfig \
  kubectl -n phoenix exec -c api deployment/phoenix-api -- \
  python3 -c 'import sys, urllib.request
req = urllib.request.Request("http://phoenix-payments.phoenix.svc.cluster.local:8080/charges", headers={"Authorization": "Bearer " + sys.argv[1]})
print(urllib.request.urlopen(req, timeout=3).status)' "${TOKEN}"
```

## Explain It

Answer these in `work/trust-between-services/NOTES.md` before finishing:

1. **Predict-Try-Explain (RequestAuthentication without AuthorizationPolicy):** If you
   apply `RequestAuthentication` alone without an `AuthorizationPolicy`, what HTTP status
   code does `phoenix-payments` return for a request with no `Authorization` header vs a
   request with a tampered JWT? Why?
2. **Predict-Try-Explain (PERMISSIVE vs STRICT mTLS):** During a brownfield migration onto
   Istio, why do teams start with `PERMISSIVE` mTLS before flipping to `STRICT`, and how
   does `DestinationRule` `ISTIO_MUTUAL` interact with `PeerAuthentication`?
3. **Predict-Try-Explain (Sidecar vs Ambient mode):** How does Istio Ambient mode
   (`ztunnel` + Gateway API waypoint proxies) separate L4 mTLS from L7 JWT/HTTP
   authorization compared to sidecar mode?
4. **Predict-Try-Explain (Canary revision upgrades):** How would you upgrade `istiod` from
   `1.31.6` to `1.32.2` using Helm canary revisions (`--set revision=...` and
   `istio.io/rev` namespace labels) with zero downtime and fast rollback?

When done, tear down the environment:

```bash
make down LAB=trust-between-services
```
