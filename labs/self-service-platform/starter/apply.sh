#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 29 (self-service-platform).
# Complete the multi-tenant, PlatformApp CRD, scaling/metrics, Flux GitOps,
# and 5-fault remediation manifests in manifests/ and flux-repo/.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/"
