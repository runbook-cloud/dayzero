#!/usr/bin/env bash
set -euo pipefail

# Apply Lab 10 Kueue v1beta2 GPU multi-tenancy topology.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/kueue-topology.yaml" >/dev/null

for cq in team-payments-cq team-risk-cq; do
  for _ in $(seq 1 30); do
    active="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get clusterqueue "${cq}" -o jsonpath='{.status.conditions[?(@.type=="Active")].status}' 2>/dev/null || true)"
    if [ "${active}" = "True" ]; then
      break
    fi
    sleep 1
  done
done
