#!/usr/bin/env bash
set -euo pipefail

# Tear down Lab 19 (metrics-that-answer-questions): delete the lab-scoped kind
# cluster without touching ~/.kube/config.

if [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

TMP_KUBECONFIG=""
cleanup() {
  if [ -n "${TMP_KUBECONFIG}" ] && [ -f "${TMP_KUBECONFIG}" ]; then
    rm -f "${TMP_KUBECONFIG}"
  fi
}
trap cleanup EXIT

DELETE_KUBECONFIG="${DAYZERO_KUBECONFIG:-}"
if [ -z "${DELETE_KUBECONFIG}" ] || [ ! -f "${DELETE_KUBECONFIG}" ]; then
  TMP_KUBECONFIG="$(mktemp "${TMPDIR:-/tmp}/dayzero-down-kubeconfig.XXXXXX")"
  chmod 600 "${TMP_KUBECONFIG}"
  DELETE_KUBECONFIG="${TMP_KUBECONFIG}"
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
  kind delete cluster --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${DELETE_KUBECONFIG}"
else
  echo "kind cluster ${DAYZERO_CLUSTER_PREFIX} already absent"
fi
