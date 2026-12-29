#!/usr/bin/env bash
set -euo pipefail

# Reference pipeline script for Lab 14 (commit-to-cluster):
# 1. Build and push phoenix-api to the isolated local OCI registry.
# 2. Generate CycloneDX SBOM and vulnerability scan JSON via pinned Trivy.
# 3. Generate offline Cosign keypair, sign immutable image digest, and verify.
# 4. Apply Kyverno verifyImages ClusterPolicy (Enforce) and deploy by digest.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_STATE_DIR and DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

REG_ENV="${DAYZERO_STATE_DIR}/registry.env"
if [ ! -f "${REG_ENV}" ]; then
  echo "error: ${REG_ENV} not found; run make up LAB=commit-to-cluster first" >&2
  exit 1
fi

REG_HOST_ADDR="$(awk -F= '$1 == "REG_HOST_ADDR" { print $2 }' "${REG_ENV}")"
REG_CLUSTER_ADDR="$(awk -F= '$1 == "REG_CLUSTER_ADDR" { print $2 }' "${REG_ENV}")"

TRIVY_IMAGE="ghcr.io/aquasecurity/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36"
COSIGN_IMAGE="ghcr.io/sigstore/cosign/cosign:v3.1.7@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ARTIFACTS_DIR="${DAYZERO_STATE_DIR}/artifacts"
KEYS_DIR="${DAYZERO_STATE_DIR}/keys"
mkdir -p "${ARTIFACTS_DIR}" "${KEYS_DIR}"

HOST_TAG="${REG_HOST_ADDR}/phoenix-api:v1"
docker build -q -t "${HOST_TAG}" "${SCRIPT_DIR}/app" >/dev/null
docker push -q "${HOST_TAG}" >/dev/null

DIGEST="$(docker inspect --format='{{index .RepoDigests 0}}' "${HOST_TAG}" | awk -F@ '{print $2}')"
if [ -z "${DIGEST}" ]; then
  echo "error: failed to resolve pushed image digest for ${HOST_TAG}" >&2
  exit 1
fi

CLUSTER_IMAGE_REF="${REG_CLUSTER_ADDR}/phoenix-api@${DIGEST}"

case "$(uname -m)" in
  arm64|aarch64) TARGET_PLATFORM="linux/arm64" ;;
  *)             TARGET_PLATFORM="linux/amd64" ;;
esac

# Generate CycloneDX SBOM and vulnerability scan JSON via pinned Trivy container (stdout, zero bind mounts).
docker run --rm --network kind \
  "${TRIVY_IMAGE}" \
  image --insecure --quiet --platform "${TARGET_PLATFORM}" \
  --format cyclonedx \
  "${CLUSTER_IMAGE_REF}" > "${ARTIFACTS_DIR}/sbom.cdx.json"

docker run --rm --network kind \
  "${TRIVY_IMAGE}" \
  image --insecure --quiet --platform "${TARGET_PLATFORM}" \
  --format json --severity HIGH,CRITICAL \
  "${CLUSTER_IMAGE_REF}" > "${ARTIFACTS_DIR}/trivy-scan.json"

# Generate offline Cosign keypair via pinned Cosign container (docker cp, zero bind mounts).
if [ ! -f "${KEYS_DIR}/cosign.key" ] || [ ! -f "${KEYS_DIR}/cosign.pub" ]; then
  KEYGEN_CID="$(docker create -u 0:0 -e COSIGN_PASSWORD="" -w /tmp "${COSIGN_IMAGE}" generate-key-pair)"
  docker start -a "${KEYGEN_CID}" >/dev/null
  docker cp "${KEYGEN_CID}:/tmp/cosign.key" "${KEYS_DIR}/cosign.key"
  docker cp "${KEYGEN_CID}:/tmp/cosign.pub" "${KEYS_DIR}/cosign.pub"
  docker rm -f "${KEYGEN_CID}" >/dev/null
  chmod 600 "${KEYS_DIR}/cosign.key"
fi

COSIGN_PRIVATE_KEY="$(cat "${KEYS_DIR}/cosign.key")"
COSIGN_PUBLIC_KEY="$(cat "${KEYS_DIR}/cosign.pub")"

# Sign immutable digest with Cosign (legacy signature format for Kyverno verifyImages compatibility) and verify.
docker run --rm --network kind \
  -e COSIGN_PASSWORD="" \
  -e "COSIGN_PRIVATE_KEY=${COSIGN_PRIVATE_KEY}" \
  "${COSIGN_IMAGE}" \
  sign --key env://COSIGN_PRIVATE_KEY \
  --allow-http-registry \
  --allow-insecure-registry \
  --use-signing-config=false \
  --tlog-upload=false \
  --new-bundle-format=false \
  --yes \
  "${CLUSTER_IMAGE_REF}" >/dev/null

docker run --rm --network kind \
  -e "COSIGN_PUBLIC_KEY=${COSIGN_PUBLIC_KEY}" \
  "${COSIGN_IMAGE}" \
  verify --key env://COSIGN_PUBLIC_KEY \
  --insecure-ignore-tlog \
  --new-bundle-format=false \
  --allow-http-registry \
  --allow-insecure-registry \
  "${CLUSTER_IMAGE_REF}" >/dev/null

# Render and apply Kyverno v1.20.0 ImageValidatingPolicy (policies.kyverno.io/v1, Deny).
POLICY_FILE="${ARTIFACTS_DIR}/kyverno-verify.yaml"
{
  cat <<EOF
apiVersion: policies.kyverno.io/v1
kind: ImageValidatingPolicy
metadata:
  name: verify-phoenix-images
spec:
  validationActions:
    - Deny
  credentials:
    allowInsecureRegistry: true
  matchConstraints:
    namespaceSelector:
      matchLabels:
        kubernetes.io/metadata.name: phoenix
    resourceRules:
      - apiGroups: [""]
        apiVersions: ["v1"]
        operations: ["CREATE", "UPDATE"]
        resources: ["pods"]
  matchImageReferences:
    - glob: "${REG_CLUSTER_ADDR}/phoenix-*"
  attestors:
    - name: cosignKey
      cosign:
        key:
          data: |-
EOF
  sed 's/^/            /' "${KEYS_DIR}/cosign.pub"
  cat <<'EOF'
        ctlog:
          insecureIgnoreTlog: true
          insecureIgnoreSCT: true
  validations:
    - expression: >-
        images.containers.map(image, verifyImageSignatures(image, [attestors.cosignKey])).all(e, e > 0)
      message: "Image signature verification failed for phoenix workload"
EOF
} > "${POLICY_FILE}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${POLICY_FILE}" >/dev/null
# Allow Kyverno admission webhook a brief moment to sync the new ImageValidatingPolicy.
sleep 3

# Deploy phoenix-api referencing the immutable signed digest.
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-api
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-api
  template:
    metadata:
      labels:
        app: phoenix-api
    spec:
      containers:
        - name: api
          image: ${CLUSTER_IMAGE_REF}
          ports:
            - containerPort: 8080
          readinessProbe:
            httpGet:
              path: /
              port: 8080
            initialDelaySeconds: 2
            periodSeconds: 3
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-api --timeout=120s >/dev/null
echo "Signed and deployed ${CLUSTER_IMAGE_REF}"
