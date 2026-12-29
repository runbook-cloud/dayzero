#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 23 (trust-between-services).
# Complete the Istio security manifests in manifests/ so phoenix enforces
# STRICT mTLS, JWT authentication, and L7 principal + method authorization.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/"
