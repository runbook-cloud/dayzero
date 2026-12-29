# Lab 22 Notes: Compare Argo CD and Flux GitOps Reconciliation End-to-End (CGOA/CAPA)

## Context

- Goal: reconcile the same in-cluster Gitea Kustomize repository simultaneously using Argo CD (`Application` -> `phoenix-argocd`) and Flux (`GitRepository` + `Kustomization` -> `phoenix-flux`), verifying drift self-healing and Git commit rollouts on both engines.
- Side-by-side GitOps comparison:

## Decision

- Argo CD `syncPolicy.automated` (`prune: true`, `selfHeal: true`) vs Flux `GitRepository` + `Kustomization` (`interval: 10s`, `prune: true`, `wait: true`):
- Kustomize base + overlay layout shared cleanly by both controllers:

## Options rejected

- Using imperative CI `kubectl apply` pushes instead of pull-based continuous reconciliation:
- Managing the same namespace with both Argo CD and Flux simultaneously (causes reconciliation fighting):

## Failure modes

- Break It #1 (mutating replicas manually in both namespaces and comparing how quickly Argo CD vs Flux self-heals):
- Break It #2 (pushing a Git commit updating `APP_VERSION` from `v1` to `v2` and inspecting Argo CD `Application` status vs Flux `Kustomization` revision):
- Predict, Try, Explain (`cgoa`, `capa`) observations:

## What I would change at 10x scale

- Scaling GitOps across 50 clusters (Argo CD ApplicationSets + hub-and-spoke vs Flux per-cluster pull agents + OCI artifacts, webhook event-driven sync instead of short polling intervals, signed Git commits/OCI artifacts, and multi-tenant RBAC/AppProjects/serviceAccountName):
