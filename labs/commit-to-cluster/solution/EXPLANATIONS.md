# Lab 14 Reference Explanations: Build an End-to-End Signed CI/CD Pipeline from Commit to Cluster

Do not read this file until you have completed the Predict, Try, Explain exercises in `README.md` and recorded your own answers in `work/commit-to-cluster/NOTES.md`.

## Predict, Try, Explain Reference Notes

### 1. Immutable digests, OCI signing, and Kyverno `verifyImages` (`kca/fundamentals/oci-images`, `kca/writing-policies/verify-image-rules`, `cgoa/principles/versioned-and-immutable`)

- **Why digest pinning (`@sha256:...`) matters even when images are signed:**
  Tags like `:v1` or `:latest` are mutable pointers in an OCI registry. Signing a tag without verifying and pinning the digest allows a compromised registry or tag overwrite to serve a different image between admission and pull (TOCTOU). Setting `verifyDigest: true` and `mutateDigest: true` in Kyverno `verifyImages` resolves and pins the exact verified digest on the Pod spec before kubelet pulls the image.
- **How Kyverno v1.20.0 `ImageValidatingPolicy` (`policies.kyverno.io/v1`) enforces trust at admission:**
  Kyverno `v1.20.0` uses CEL-based `ImageValidatingPolicy` instead of legacy `kyverno.io/v1` `ClusterPolicy`. When a Pod is created in `phoenix`, Kyverno's admission webhook evaluates `images.containers.map(image, verifyImageSignatures(image, [attestors.cosignKey])).all(e, e > 0)` against the registry's Cosign signature artifact and denies any unsigned image or image signed by an untrusted key (`validationActions: [Deny]`).
- **Official references:**
  - Kyverno Verify Image Rules: https://kyverno.io/docs/writing-policies/verify-images/
  - Sigstore Cosign: https://docs.sigstore.dev/cosign/system_config/installation/

### 2. CI/CD supply-chain gates, SBOMs, and GitOps handoff (`cnpa/observability-security/security-in-cicd`, `cnpe/security-policy/audit-trails-sbom-compliance`, `cnpe/security-policy/pipeline-security-scanning`)

- **Why SBOMs (`CycloneDX`) and vulnerability scanning belong in CI before signing:**
  Generating a CycloneDX SBOM and scanning with Trivy prior to signing ensures that only scanned artifacts receive a trusted signature, and preserves a complete software bill of materials for retroactive zero-day triage (e.g., querying which deployed digests contain a newly disclosed CVE without re-scanning every running pod).
- **CI to GitOps handoff (`cgoa/related-practices/ci-and-cd`):**
  CI owns building, scanning, SBOM generation, and signing immutable artifacts, then commits the verified `@sha256:` digest to the GitOps repository; CD reconciles that immutable digest to the cluster while Kyverno independently re-verifies the signature at admission time.
- **Official references:**
  - Trivy SBOM & Image Scanning: https://trivy.dev/docs/latest/
