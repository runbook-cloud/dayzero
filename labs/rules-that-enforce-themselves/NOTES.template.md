# Lab 27: Rules That Enforce Themselves - Notes

## Context

Summarize Ledger's admission control, mutation, tenant namespace bootstrapping,
exception handling, and offline policy unit-testing requirements with Kyverno.

## Decision

Document the `ValidatingPolicy`, `PolicyException`, `MutatingPolicy`,
`GeneratingPolicy`, `DeletingPolicy`, and `kyverno test` suite you wrote.

## Options rejected

Compare Kyverno CEL policies (`policies.kyverno.io/v1`) vs Kubernetes native
`ValidatingAdmissionPolicy` and OPA Gatekeeper Rego constraints.

## Failure modes

Record what happened during the Break It exercises (denied non-compliant pod,
exempted legacy pod, mutated pod defaults, auto-generated `NetworkPolicy`).

## What I would change at 10x scale

Explain how you would scale Kyverno admission replicas for HA, bound webhook
failurePolicy/timeoutSeconds, and restrict `PolicyException` creation by namespace
and RBAC in production.
