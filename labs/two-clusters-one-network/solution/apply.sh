#!/usr/bin/env bash
set -euo pipefail

# Apply Cilium Cluster Mesh global services to east and west, plus BGP Control
# Plane and Egress Gateway policies to east.

if [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG and DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"
WEST_KUBECONFIG="${DAYZERO_STATE_DIR}/west.kubeconfig"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/east-global-service.yaml"
kubectl --kubeconfig "${WEST_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/west-global-service.yaml"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/east-bgp-and-egress.yaml"
