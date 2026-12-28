# Lab 9 Notes: Multi-Environment GitOps with Argo CD (`gitops-from-zero`)

Use this file to record your design decisions, trade-offs, and answers to the questions in `labs/gitops-from-zero/README.md`.

## Context

- Why does Ledger manage `phoenix-staging` and `phoenix-prod` via pull-based GitOps (Argo CD) instead of running `kubectl apply` from CI pipelines?
- How do the four OpenGitOps principles (Declarative, Versioned & Immutable, Pulled Automatically, Continuously Reconciled) map to this setup?

## Decision

- How did you structure your Kustomize base + environment overlays (`overlays/staging`, `overlays/prod`), `AppProject/phoenix` guardrails, `syncPolicy` (`prune` + `selfHeal`), and sync wave annotations?
- Why did you pick directory-per-environment overlays over branch-per-environment?

## Options rejected

- What alternative designs did you consider (for example branch-per-env, manual sync without `selfHeal`, disabling `prune`, or allowing wildcard `default` AppProject destinations) and why did you reject them?

## Failure modes

- What happens when an engineer runs `kubectl scale` manually on `phoenix-staging` with `selfHeal: true`?
- What happens when a manifest is deleted from Git with `prune: true` versus `prune: false`?
- What happens when someone tries to roll back via `kubectl rollout undo` while Argo CD auto-sync is enabled?

## What I would change at 10x scale

- How does Ledger scale this GitOps workflow across 50 services and 20 clusters (ApplicationSets, mono-repo vs poly-repo, webhook-triggered sync instead of 10s polling, secrets management via SOPS/ESO, separating CI build repos from CD config repos)?
- How do you roll out an Argo CD upgrade or AppProject change without accidentally pruning production workloads?
