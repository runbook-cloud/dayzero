# Lab 2 Notes: Write a Controller (`wren-operator`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/write-a-controller/README.md`.

## Context

- What self-service problem is `wren-operator` solving for Ledger's product teams (`phoenix-*`)?
- Which state is owned by a `ServiceConfig` (and garbage-collected via `ownerReferences`) versus shared across services (and cleaned up via a finalizer)?

## Decision

- How did you structure your CRD schema, CEL validation rules, `ValidatingAdmissionPolicy`, reconciliation loop, status updates, finalizer cleanup, and leader election?
- Why did you choose your watch/requeue strategy and `Lease` timing parameters?

## Options rejected

- What alternative designs did you consider (for example polling on a timer instead of watching owned objects, putting cleanup logic in a validating webhook, relying only on `ownerReferences` instead of finalizers, or running a single replica without leader election) and why did you reject them?

## Failure modes

- What happens when a `ServiceConfig` is deleted while `wren-operator` is stopped?
- What happens when the active leader crashes mid-reconcile or loses network access to the API server?
- What happens when two reconciles race to update the shared `wren-service-registry` ConfigMap or when a manual edit drifts an owned ConfigMap?

## What I would change at 10x scale

- What breaks when Ledger grows to thousands of `ServiceConfig` resources across hundreds of namespaces (shared registry ConfigMap contention/1 MiB etcd limit, informer memory, API QPS/burst, workqueue concurrency, CRD version migration)?
- How would you safely roll out a new version of `wren-operator` and its CRD schema, and how would you roll back if a release starts mis-reconciling?
