#!/usr/bin/env bash
set -euo pipefail
# shellcheck source=scripts/lib.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

LAB="${1:-}"
dayzero_require_known_lab "${LAB}"
dayzero_setup_env "${LAB}"

LAB_DIR="${DAYZERO_REPO_ROOT}/labs/${LAB}"
DOWN_RC=0
if [ -x "${LAB_DIR}/env/down.sh" ]; then
  set +e
  "${LAB_DIR}/env/down.sh"
  DOWN_RC=$?
  set -e
fi

if command -v kind >/dev/null 2>&1; then
  TMP_KC_DIR="$(dayzero_mktemp_dir "dayzero-down")"
  trap 'rm -rf "${TMP_KC_DIR}"' EXIT
  KIND_CLUSTERS="$(kind get clusters 2>/dev/null || true)"
  while IFS= read -r cluster; do
    case "${cluster}" in
      "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}"-*)
        kind delete cluster --name "${cluster}" --kubeconfig "${TMP_KC_DIR}/kubeconfig" || DOWN_RC=1 ;;
    esac
  done <<< "${KIND_CLUSTERS}"
fi

if command -v limactl >/dev/null 2>&1; then
  LIMA_VMS="$(limactl list -q 2>/dev/null || true)"
  while IFS= read -r vm; do
    case "${vm}" in
      "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}"-*) limactl delete --force "${vm}" || DOWN_RC=1 ;;
    esac
  done <<< "${LIMA_VMS}"
fi

if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  CIDS="$(docker ps -aq --filter "label=dev.dayzero.prefix=${DAYZERO_CLUSTER_PREFIX}" 2>/dev/null || true)"
  while IFS= read -r cid; do [ -n "${cid}" ] && { docker rm -f "${cid}" >/dev/null || DOWN_RC=1; }; done <<< "${CIDS}"
  NIDS="$(docker network ls -q --filter "label=dev.dayzero.prefix=${DAYZERO_CLUSTER_PREFIX}" 2>/dev/null || true)"
  while IFS= read -r nid; do [ -n "${nid}" ] && { docker network rm "${nid}" >/dev/null 2>&1 || true; }; done <<< "${NIDS}"
fi

rm -rf "${DAYZERO_STATE_DIR}"
exit "${DOWN_RC}"
