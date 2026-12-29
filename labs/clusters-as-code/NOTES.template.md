# Lab 18 Notes: Provision and Test Local Kubernetes Clusters as Code with OpenTofu

## Context

- Goal: author reusable OpenTofu HCL modules (`modules/tenant`) with variable validation, native `tofu test` mock tests, isolated state and kubeconfig, and drift detection/remediation (`tofu plan -detailed-exitcode` + `tofu apply`) for multi-tenant Kubernetes namespaces.
- Declarative infrastructure requirements:

## Decision

- Module structure (`for_each` over `var.tenants`), isolated `config_path = var.kubeconfig_path`, and state file under `DAYZERO_STATE_DIR/tofu/`:
- Native `tofu test` (`mock_provider "kubernetes"`) vs live integration checks:

## Options rejected

- Imperative `kubectl` scripts without declarative state tracking or drift detection:
- Storing `terraform.tfstate` inside the git working directory or using `~/.kube/config`:

## Failure modes

- Break It #1 (mutating a managed Deployment live with `kubectl scale` and observing `tofu plan -detailed-exitcode` exit 2 -> `tofu apply` remediation):
- Break It #2 (passing an invalid `replicas = 0` variable and verifying HCL `validation` rejects it before any API call):
- Predict, Try, Explain (`cgoa`, `cnpa`, `cnpe`) observations:

## What I would change at 10x scale

- Scaling OpenTofu across 50 clusters and 100 teams (encrypted remote state with locking such as S3 + DynamoDB/GCS, state-per-environment blast-radius isolation, PR-driven `tofu plan` + OPA/Rego policy checks over `tofu show -json`, scheduled drift detection jobs, and handoff to GitOps controllers for app workloads):
