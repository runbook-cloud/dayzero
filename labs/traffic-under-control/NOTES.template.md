# Lab 24: Traffic Under Control - Notes

## Context

Summarize the Ledger traffic-shaping, resilience, and external egress requirements
for `phoenix-checkout`, `phoenix-flaky`, and `partner.ledger.external`.

## Decision

Document the `DestinationRule`, `VirtualService`, and `ServiceEntry` configuration
you chose, including route ordering and outlier detection thresholds.

## Options rejected

Compare Istio `VirtualService`/`DestinationRule` vs Kubernetes Gateway API `HTTPRoute`
and discuss when to use `ALLOW_ANY` vs `REGISTRY_ONLY` outbound traffic policy.

## Failure modes

Record what happened during the Break It exercises (fault injection `503`, failing
endpoint ejection under `outlierDetection`, unregistered external host under `REGISTRY_ONLY`).

## What I would change at 10x scale

Explain how you would prevent retry storms, tune circuit-breaking thresholds per
service, and manage egress gateways for external dependencies at scale.
