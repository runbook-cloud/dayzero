#!/usr/bin/env bash
set -euo pipefail

# Tear down both Lab 26 (two-clusters-one-network) kind clusters using isolated kubeconfigs.

if [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

TMP_KUBECONFIG=""
cleanup() {
  if [ -n "${TMP_KUBECONFIG}" ]; then
    rm -f "${TMP_KUBECONFIG}"
  fi
}
trap cleanup EXIT

TMP_KUBECONFIG="$(mktemp)"
chmod 600 "${TMP_KUBECONFIG}"

EAST_KC="${DAYZERO_KUBECONFIG:-${TMP_KUBECONFIG}}"
WEST_KC="${DAYZERO_STATE_DIR:+${DAYZERO_STATE_DIR}/west.kubeconfig}"
if [ -z "${WEST_KC}" ]; then
  WEST_KC="${TMP_KUBECONFIG}"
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

delete_cluster() {
  local name="$1"
  local kc="$2"
  if kind_cluster_exists "${name}"; then
    echo "Deleting kind cluster ${name}"
    kind delete cluster --name "${name}" --kubeconfig "${kc}"
  else
    echo "kind cluster ${name} already absent"
  fi
}

delete_cluster "${DAYZERO_CLUSTER_PREFIX}-east" "${EAST_KC}"
delete_cluster "${DAYZERO_CLUSTER_PREFIX}-west" "${WEST_KC}"
