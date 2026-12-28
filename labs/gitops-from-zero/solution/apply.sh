#!/usr/bin/env bash
set -euo pipefail

# Push repo/ to the local in-cluster Gitea server and apply Argo CD
# AppProject and Applications for phoenix-staging and phoenix-prod.

if [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG and DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

# shellcheck disable=SC1091
source "${DAYZERO_STATE_DIR}/ports.env"

TMP_GIT="$(mktemp -d "${TMPDIR:-/tmp}/dayzero-gitops-push.XXXXXX")"
cleanup() {
  rm -rf "${TMP_GIT}"
}
trap cleanup EXIT

cp -Rp "${WORK_DIR}/repo/." "${TMP_GIT}/"
(
  cd "${TMP_GIT}"
  git init -b main >/dev/null
  git config user.name "Ledger Platform"
  git config user.email "platform@ledger.example"
  git add .
  git commit -m "Initialize phoenix-gitops staging and prod overlays" >/dev/null
  git remote add origin "${GIT_REPO_URL}"
  git push -f -u origin main >/dev/null 2>&1
)

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/argocd/project.yaml" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/argocd/applications.yaml" >/dev/null

for app in phoenix-staging phoenix-prod; do
  for _ in $(seq 1 45); do
    sync_st="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argocd get application "${app}" -o jsonpath='{.status.sync.status}' 2>/dev/null || true)"
    health_st="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argocd get application "${app}" -o jsonpath='{.status.health.status}' 2>/dev/null || true)"
    if [ "${sync_st}" = "Synced" ] && [ "${health_st}" = "Healthy" ]; then
      break
    fi
    sleep 2
  done
done
