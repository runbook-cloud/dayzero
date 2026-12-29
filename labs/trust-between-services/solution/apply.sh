#!/usr/bin/env bash
set -euo pipefail

# Apply Istio PeerAuthentication, DestinationRule, RequestAuthentication,
# and AuthorizationPolicy manifests for Lab 23 (trust-between-services).

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/"
