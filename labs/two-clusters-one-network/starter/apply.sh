#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 26 (two-clusters-one-network).
# Complete the global service annotations and BGP/Egress Gateway manifests
# in manifests/ for east and west clusters.

if [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG and DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"
WEST_KUBECONFIG="${DAYZERO_STATE_DIR}/west.kubeconfig"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/east-global-service.yaml"
kubectl --kubeconfig "${WEST_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/west-global-service.yaml"
if [ -f "${WORK_DIR}/manifests/east-bgp-and-egress.yaml" ]; then
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/east-bgp-and-egress.yaml"
fi
