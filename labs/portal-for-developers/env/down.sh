#!/usr/bin/env bash
set -euo pipefail

# Tear down Lab 28 (portal-for-developers) kind cluster using an isolated kubeconfig.

if [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KUBECONFIG_ARG="${DAYZERO_KUBECONFIG:-}"
TMP_KUBECONFIG=""
cleanup() {
  if [ -n "${TMP_KUBECONFIG}" ]; then
    rm -f "${TMP_KUBECONFIG}"
  fi
}
trap cleanup EXIT

if [ -z "${KUBECONFIG_ARG}" ]; then
  TMP_KUBECONFIG="$(mktemp)"
  chmod 600 "${TMP_KUBECONFIG}"
  KUBECONFIG_ARG="${TMP_KUBECONFIG}"
fi

kind_cluster_exists() {
  local target="$1"
  local existing
  while IFS= read -r existing; do
    if [ "${existing}" = "${target}" ]; then
      return 0
    fi
  done < <(kind get clusters 2>/dev/null || true)
  return 1
}

if kind_cluster_exists "${DAYZERO_CLUSTER_PREFIX}"; then
  echo "Deleting kind cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind delete cluster --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${KUBECONFIG_ARG}"
else
  echo "kind cluster ${DAYZERO_CLUSTER_PREFIX} already absent"
fi

docker rmi -f "wren-portal:${DAYZERO_CLUSTER_PREFIX}" >/dev/null 2>&1 || true
