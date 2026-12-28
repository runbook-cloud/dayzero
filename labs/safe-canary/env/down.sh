#!/usr/bin/env bash
set -euo pipefail

# Tear down ONLY the Lab 8 kind cluster matching DAYZERO_CLUSTER_PREFIX,
# never reading or modifying ~/.kube/config.

if [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/dayzero-down.XXXXXX")"
cleanup() {
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

DELETE_KUBECONFIG="${TMP_DIR}/empty.kubeconfig"
if [ -n "${DAYZERO_STATE_DIR:-}" ] && [ -f "${DAYZERO_STATE_DIR}/host.kubeconfig" ]; then
  DELETE_KUBECONFIG="${DAYZERO_STATE_DIR}/host.kubeconfig"
elif [ -n "${DAYZERO_KUBECONFIG:-}" ] && [ -f "${DAYZERO_KUBECONFIG}" ]; then
  DELETE_KUBECONFIG="${DAYZERO_KUBECONFIG}"
else
  : > "${DELETE_KUBECONFIG}"
  chmod 600 "${DELETE_KUBECONFIG}"
fi

while IFS= read -r cluster; do
  case "${cluster}" in
    "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}-"*)
      echo "Deleting kind cluster ${cluster}"
      kind delete cluster --name "${cluster}" --kubeconfig "${DELETE_KUBECONFIG}"
      ;;
  esac
done < <(kind get clusters 2>/dev/null || true)
