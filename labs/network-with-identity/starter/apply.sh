#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 25 (network-with-identity).
# Complete manifests/ledger-policy.yaml to enforce L3/L4 identity and L7 HTTP
# ingress rules on phoenix-ledger.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/"
