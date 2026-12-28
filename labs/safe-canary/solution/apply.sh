#!/usr/bin/env bash
set -euo pipefail

# Apply Lab 8 AnalysisTemplate, Canary Rollout, and Blue-Green Rollout manifests.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/analysis-template.yaml" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/canary-rollout.yaml" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/bluegreen-rollout.yaml" >/dev/null

for ro in phoenix-canary phoenix-bluegreen; do
  for _ in $(seq 1 45); do
    phase="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n rollouts get rollout "${ro}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
    if [ "${phase}" = "Healthy" ]; then
      break
    fi
    sleep 2
  done
done
