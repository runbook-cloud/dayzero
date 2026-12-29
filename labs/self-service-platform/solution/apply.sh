#!/usr/bin/env bash
set -euo pipefail

# Apply multi-tenant guardrails, self-service PlatformApp CRD + sample CR,
# scaling/PDB/FinOps+DORA metrics, 5-fault remediations, and Flux GitOps baseline.

if [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG and DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"
PORTS_FILE="${DAYZERO_STATE_DIR}/ports.env"

if [ ! -f "${PORTS_FILE}" ]; then
  echo "error: ${PORTS_FILE} not found; run make up first" >&2
  exit 1
fi

GIT_REPO_URL=""
while IFS='=' read -r k v; do
  [ "${k}" = "GIT_REPO_URL" ] && GIT_REPO_URL="${v}"
done < "${PORTS_FILE}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/tenants.yaml"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/platform-api-crd.yaml"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" wait --for=condition=Established crd/platformapps.platform.ledger.io --timeout=60s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/platform-app-sample.yaml"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/scaling-and-metrics.yaml"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/remediate-faults.yaml"

# Push Flux baseline repo to Gitea and resume Kustomization/platform-baseline (Fault 5).
TMP_REPO="$(mktemp -d)"
cleanup() { rm -rf "${TMP_REPO}"; }
trap cleanup EXIT

cp -R "${WORK_DIR}/flux-repo/." "${TMP_REPO}/"
(
  cd "${TMP_REPO}"
  git init -b main >/dev/null
  git config user.name "Ledger Platform"
  git config user.email "platform@ledger.example"
  git add .
  git commit -m "Publish platform baseline manifests" >/dev/null
  git remote add origin "${GIT_REPO_URL}"
  git push --force origin main >/dev/null 2>&1
)

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n flux-system patch kustomization platform-baseline \
  --type=merge -p '{"spec":{"suspend":false}}' >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n platform-ops rollout status deployment/phoenix-billing --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n platform-ops rollout status deployment/wren-platform-metrics --timeout=120s >/dev/null
