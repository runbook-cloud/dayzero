# Lab 14: Build an End-to-End Signed CI/CD Pipeline from Commit to Cluster (`commit-to-cluster`)

## Situation

Ledger's security policy requires every `phoenix-*` container image deployed to Kubernetes to be built reproducibly, scanned for `HIGH`/`CRITICAL` vulnerabilities, accompanied by a CycloneDX SBOM, cryptographically signed with Cosign, deployed by immutable `@sha256:` digest, and enforced at admission time by Kyverno `verifyImages`.

Your task is to implement the end-to-end local supply-chain pipeline (`work/commit-to-cluster/apply.sh`) that builds `phoenix-api`, pushes it to an isolated local OCI registry, scans and generates a CycloneDX SBOM with Trivy, signs and verifies the digest with Cosign, enforces a Kyverno `verifyImages` `ClusterPolicy`, and deploys the signed digest into namespace `phoenix`.

**Environment:**
- `make up LAB=commit-to-cluster` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`), an isolated local OCI registry container (`dayzero-commit-to-cluster-registry`, bound to a free `127.0.0.1` port and attached to the `kind` Docker network), and Kyverno `v1.20.0` (`admissionController` configured with `features.registryClient.allowInsecure=true`). All container images (including Trivy `v0.77.0` and Cosign `v3.1.7`) are pinned to verified multi-arch digests; zero host installs of `trivy` or `cosign` are required and `~/.kube/config` is untouched.
- **Measured memory:** `~1.00 GiB` combined peak (`978.6 MiB` `kind` control-plane + `25.72 MiB` local OCI registry after pipeline run and acceptance tests; `939 MiB` + `4.34 MiB` baseline), measured via `docker stats --no-stream --format '{{.Name}} {{.MemUsage}}'` on Apple Silicon macOS with Colima (fits comfortably within the 6 GiB budget).

## Build

Implement `work/commit-to-cluster/apply.sh` (using `work/commit-to-cluster/app/Dockerfile` and `server.py`) to execute the full commit-to-cluster pipeline:

1. **Build and push:**
   - Read `REG_HOST_ADDR` and `REG_CLUSTER_ADDR` from `${DAYZERO_STATE_DIR}/registry.env`.
   - Build and push `${REG_HOST_ADDR}/phoenix-api:v1` and capture its immutable digest (`sha256:...`).
2. **SBOM and vulnerability scan (Trivy `v0.77.0` container on `--network kind`):**
   - Generate `${DAYZERO_STATE_DIR}/artifacts/sbom.cdx.json` (`--format cyclonedx`).
   - Generate `${DAYZERO_STATE_DIR}/artifacts/trivy-scan.json` (`--format json --severity HIGH,CRITICAL`).
3. **Offline Cosign signing and verification (Cosign `v3.1.7` container on `--network kind`):**
   - Generate an offline ECDSA keypair in `${DAYZERO_STATE_DIR}/keys/cosign.key` and `cosign.pub`.
   - Sign `${REG_CLUSTER_ADDR}/phoenix-api@<digest>` (`--allow-insecure-registry --tlog-upload=false --new-bundle-format=false --yes`) and verify it with `cosign verify`.
4. **Kyverno `ImageValidatingPolicy` admission policy and digest-pinned deployment:**
   - Apply `ImageValidatingPolicy/verify-phoenix-images` (`policies.kyverno.io/v1`, `validationActions: [Deny]`, `credentials.allowInsecureRegistry: true`, matching `${REG_CLUSTER_ADDR}/phoenix-*` pods in namespace `phoenix`, verifying Cosign signatures via CEL `verifyImageSignatures(...)` against `cosign.pub`).
   - Deploy `Deployment/phoenix-api` in namespace `phoenix` referencing `${REG_CLUSTER_ADDR}/phoenix-api@<digest>` and wait for rollout.

## Acceptance Criteria

Running `make check LAB=commit-to-cluster` executes `labs/commit-to-cluster/acceptance/` and verifies:

1. `Test01_SBOMAndScanArtifactsGenerated`: `${DAYZERO_STATE_DIR}/artifacts/sbom.cdx.json` (valid `CycloneDX` JSON) and `trivy-scan.json` exist and parse cleanly.
2. `Test02_SignedImageVerifiedAndDeployed`: `Deployment/phoenix-api` is Ready in `phoenix`, uses an immutable `@sha256:` image under `${REG_CLUSTER_ADDR}/`, and passes independent `cosign verify` against `${DAYZERO_STATE_DIR}/keys/cosign.pub`.
3. `Test03_KyvernoRejectsUnsignedImage`: pushing an unsigned image (`phoenix-unsigned:v1`) and attempting to schedule a Pod in `phoenix` is rejected at admission by Kyverno `verify-phoenix-images`.

## Milestones

### Milestone 1: Build, Scan, SBOM, and Cosign Signing (120-180 min)
- Run `make up LAB=commit-to-cluster` and inspect `.state/commit-to-cluster/registry.env`.
- Implement build, push, Trivy SBOM/scan, and Cosign sign/verify in `work/commit-to-cluster/apply.sh`.

### Milestone 2: Kyverno `verifyImages` Admission Enforcement (120-180 min)
- Apply `ImageValidatingPolicy/verify-phoenix-images` (`Deny`) and deploy `Deployment/phoenix-api` by immutable digest.
- Verify the full suite with `make check LAB=commit-to-cluster`.

## Break It

After all acceptance tests pass, run these two scenarios against your cluster and record what you observe in `work/commit-to-cluster/NOTES.md`:

1. **Deploy an unsigned image:**
   Push an unsigned tag to the local registry and run `kubectl --kubeconfig .state/commit-to-cluster/kubeconfig -n phoenix run unsigned-test --image="<REG_CLUSTER_ADDR>/phoenix-unsigned:v1" --restart=Never` to observe Kyverno's admission denial message.
2. **Sign with a different (untrusted) keypair:**
   Generate a throwaway Cosign keypair, sign `phoenix-unsigned:v1` with that untrusted key, and retry `kubectl run` to confirm Kyverno still rejects the pod because the public key does not match `ImageValidatingPolicy/verify-phoenix-images`.

## Explain It

Record concise written answers in `work/commit-to-cluster/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Tags vs digests:** Why is signing a mutable tag (`:v1`) unsafe without `verifyDigest: true` and `mutateDigest: true`?
2. **Shift-left scanning + SBOMs:** Why should Trivy generate a CycloneDX SBOM and scan for CVEs before Cosign signs the image?
3. **CI vs CD boundary:** How does signing in CI and verifying in Kyverno at cluster admission reinforce GitOps security?
4. **Key management:** What are the operational tradeoffs between static Cosign keypairs, KMS-backed keys, and keyless OIDC (Sigstore Fulcio/Rekor)?
5. **What breaks at 10x scale?** Across 100 services and 10 clusters, how do you verify SLSA build provenance attestations, handle CVE exceptions (VEX), and prevent admission-webhook latency spikes?

### Predict, Try, Explain (`kca`, `cgoa`, `cnpa`, `cnpe`)

Work through both prompts against your live cluster before reading any reference notes (reference explanations live in `labs/commit-to-cluster/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Immutable digests and Kyverno `verifyImages` (`kca/fundamentals/oci-images`, `kca/writing-policies/verify-image-rules`, `cgoa/principles/versioned-and-immutable`):**
   - *Predict:* If someone tags a newly built unsigned image as `phoenix-api:v1` in the registry and tries to create a Pod using `:v1`, what happens at admission?
   - *Try:* Run Break It step 1 and inspect `kubectl --kubeconfig .state/commit-to-cluster/kubeconfig get imagevalidatingpolicy verify-phoenix-images -o yaml`.
   - *Explain:* How do `verifyDigest: true` and `mutateDigest: true` eliminate tag-mutation TOCTOU attacks?

2. **Supply-chain scanning and SBOM compliance (`cnpa/observability-security/security-in-cicd`, `cnpe/security-policy/audit-trails-sbom-compliance`, `cnpe/security-policy/pipeline-security-scanning`):**
   - *Predict:* If a zero-day CVE is announced in an Alpine package tomorrow, how does storing `sbom.cdx.json` per signed digest let you answer "are we affected?" in seconds?
   - *Try:* Inspect `.state/commit-to-cluster/artifacts/sbom.cdx.json` and `.state/commit-to-cluster/artifacts/trivy-scan.json`.
   - *Explain:* Why must SBOM generation and CVE scanning happen in the automated CI pipeline rather than ad-hoc on developer laptops?
