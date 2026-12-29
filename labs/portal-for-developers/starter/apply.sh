#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 28 (portal-for-developers).
# Complete the Backstage config, catalog entities, TypeScript plugin, and Dockerfile.

if [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"
IMAGE_TAG="wren-portal:${DAYZERO_CLUSTER_PREFIX}"

docker build -t "${IMAGE_TAG}" "${WORK_DIR}"
kind load docker-image "${IMAGE_TAG}" --name "${DAYZERO_CLUSTER_PREFIX}"

sed "s|__IMAGE__|${IMAGE_TAG}|g" "${WORK_DIR}/k8s/deployment.yaml" | \
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f -
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n wren-portal rollout status deployment/wren-portal --timeout=120s
