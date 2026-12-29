# Lab 23: Trust Between Services - Notes

## Context

Describe the Ledger service-to-service trust problem between `phoenix-api`,
`phoenix-viewer`, `unmeshed-probe`, and `phoenix-payments`.

## Decision

Document the Istio `PeerAuthentication`, `DestinationRule`, `RequestAuthentication`,
and `AuthorizationPolicy` configuration you chose.

## Options rejected

Compare Istio sidecar mode vs ambient mode (`ztunnel` + waypoint proxies), and
`PERMISSIVE` vs `STRICT` mTLS during rollout.

## Failure modes

Record what happened during the Break It exercises (plaintext probe rejection,
missing/invalid JWT, unauthorized SPIFFE principal, disallowed HTTP method).

## What I would change at 10x scale

Explain how you would manage Istio canary revision upgrades, SPIFFE trust domains
across clusters, and JWKS rotation at higher scale.
