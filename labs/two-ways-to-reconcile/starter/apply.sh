#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 22 (two-ways-to-reconcile).
# Complete the Kustomize overlays and Argo CD / Flux manifests so both
# reconcilers sync phoenix-checkout from the in-cluster Gitea repository.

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

TMP_REPO="$(mktemp -d)"
cleanup() { rm -rf "${TMP_REPO}"; }
trap cleanup EXIT

cp -R "${WORK_DIR}/gitops-repo/." "${TMP_REPO}/"
(
  cd "${TMP_REPO}"
  git init -b main >/dev/null
  git config user.name "Ledger Platform"
  git config user.email "platform@ledger.example"
  git add .
  git commit -m "Initial phoenix-checkout GitOps manifests" >/dev/null
  git remote add origin "${GIT_REPO_URL}"
  git push --force origin main >/dev/null 2>&1
)

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/argocd-app.yaml"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/flux-sync.yaml"
