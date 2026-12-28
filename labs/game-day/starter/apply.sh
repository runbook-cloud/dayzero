#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 12 (game-day).
# Applies manifests/remediation.yaml when non-empty and restarts phoenix-payments to pick up config changes.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
MANIFEST="${SCRIPT_DIR}/manifests/remediation.yaml"

if [ ! -f "${MANIFEST}" ]; then
  echo "error: ${MANIFEST} not found" >&2
  exit 1
fi

if grep -E '^[[:space:]]*kind:' "${MANIFEST}" >/dev/null 2>&1; then
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${MANIFEST}" >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout restart deployment/phoenix-payments >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-ledger --timeout=120s >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-payments --timeout=120s >/dev/null
fi
