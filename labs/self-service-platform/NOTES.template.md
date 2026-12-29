# Lab 29: Self-Service Platform - Notes

## Context

Summarize Ledger's multi-tenant platform requirements: namespace isolation, self-service
platform APIs, storage tiers, scaling/FinOps/DORA KPIs, GitOps baseline reconciliation,
API audit logging, and the 5-fault incident remediation drill.

## Decision

Document the tenant guardrails (PSA `restricted`, `ResourceQuota`, `LimitRange`, RBAC),
`PlatformApp` CRD CEL validations, HPA/PDB settings, and fault remediations you applied.

## Options rejected

Compare CRD + Crossplane composition vs raw Helm templates for tenant self-service, and
`WaitForFirstConsumer` + `Retain` vs `Immediate` + `Delete` storage classes.

## Failure modes

Record the root cause and fix for each of the 5 injected platform faults and what the
Kubernetes API audit log captured.

## What I would change at 10x scale

Explain how you would automate tenant onboarding via Crossplane/GitOps, ship API audit
logs to a SIEM, and tie OpenCost + DORA metrics into automated rightsizing workflows.
