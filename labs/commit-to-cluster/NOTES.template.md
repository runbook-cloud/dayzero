# Lab 14 Notes: Build an End-to-End Signed CI/CD Pipeline from Commit to Cluster

## Context

- Goal: build, scan, generate a CycloneDX SBOM for, sign with Cosign, and deploy `phoenix-api` by immutable OCI digest into a cluster enforcing Kyverno `verifyImages` admission policy.
- Registry, signing, and admission architecture:

## Decision

- Offline Cosign keypair + `--new-bundle-format=false` + Kyverno `verifyImages` (`mutateDigest: true`, `verifyDigest: true`, `failureAction: Enforce`):
- Trivy CycloneDX SBOM and HIGH/CRITICAL vulnerability scan placement in the pipeline:

## Options rejected

- Deploying mutable `:latest` / `:v1` tags without digest pinning or admission verification:
- Scanning images only after deployment instead of gating the CI pipeline before signing:

## Failure modes

- Break It #1 (attempting to deploy an unsigned image to `phoenix` and observing Kyverno admission denial):
- Break It #2 (signing with an untrusted keypair and verifying Kyverno still rejects the pod):
- Predict, Try, Explain (`cgoa`, `cnpa`, `kca`, `cnpe`) observations:

## What I would change at 10x scale

- Scaling signed supply-chain delivery across 100 services (keyless OIDC Sigstore/Fulcio + private Rekor or KMS-backed keys, SLSA provenance attestations verified by Kyverno `attestations`, VEX/policy exceptions for CVE triage, and GitOps digest-bump PRs):
