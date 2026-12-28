#!/usr/bin/env bash
set -euo pipefail

# Reference apply script for Lab 12 (game-day).
# Applies manifests/remediation.yaml and waits for phoenix-ledger and phoenix-payments to roll out.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${SCRIPT_DIR}/manifests/remediation.yaml" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout restart deployment/phoenix-payments >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-ledger --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-payments --timeout=120s >/dev/null
