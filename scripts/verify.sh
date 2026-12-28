#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=scripts/lib.sh
source "${SCRIPT_DIR}/lib.sh"

LAB="${1:-}"
dayzero_require_ready_lab "${LAB}"

if [ "${LAB}" = "tools-you-have-never-used" ] && [ -z "${DAYZERO_ROUND:-${ROUND:-}}" ]; then
  DAYZERO_ROUND=1 "$0" "${LAB}"
  DAYZERO_ROUND=2 "$0" "${LAB}"
  exit 0
fi

LAB_DIR="${DAYZERO_REPO_ROOT}/labs/${LAB}"
for req in starter solution acceptance; do
  [ -d "${LAB_DIR}/${req}" ] || die 1 "error: labs/${LAB}/${req} is missing"
done

HOST_KC="${HOME}/.kube/config" # dayzero:kubeconfig-guard
kc_state() { [ -e "${HOST_KC}" ] && sha256_file "${HOST_KC}" || echo "ABSENT"; }
BEFORE_KC="$(kc_state)"

VERIFY_DIR="$(dayzero_mktemp_dir "dayzero-verify-${LAB}")"
export DAYZERO_CLUSTER_PREFIX="dayzero-verify-${LAB}"
export DAYZERO_STATE_DIR="${VERIFY_DIR}/state"
export DAYZERO_KUBECONFIG="${VERIFY_DIR}/state/kubeconfig"
dayzero_setup_env "${LAB}"

check_residual_resources() {
  local found=0 items item
  if command -v kind >/dev/null 2>&1; then
    items="$(kind get clusters 2>/dev/null || true)"
    while IFS= read -r item; do
      case "${item}" in
        "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}"-*)
          echo "FAIL: residual kind cluster remains after teardown: ${item}" >&2
          found=1
          ;;
      esac
    done <<< "${items}"
  fi
  if command -v limactl >/dev/null 2>&1; then
    items="$(limactl list -q 2>/dev/null || true)"
    while IFS= read -r item; do
      case "${item}" in
        "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}"-*)
          echo "FAIL: residual Lima VM remains after teardown: ${item}" >&2
          found=1
          ;;
      esac
    done <<< "${items}"
  fi
  if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
    items="$(docker ps -aq --filter "label=dev.dayzero.prefix=${DAYZERO_CLUSTER_PREFIX}" 2>/dev/null || true)"
    while IFS= read -r item; do
      if [ -n "${item}" ]; then
        echo "FAIL: residual labelled Docker container remains after teardown: ${item}" >&2
        found=1
      fi
    done <<< "${items}"
    items="$(docker ps -a --format '{{.Names}}' 2>/dev/null || true)"
    while IFS= read -r item; do
      case "${item}" in
        "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}"-*)
          echo "FAIL: residual Docker container remains after teardown: ${item}" >&2
          found=1
          ;;
      esac
    done <<< "${items}"
    items="$(docker network ls -q --filter "label=dev.dayzero.prefix=${DAYZERO_CLUSTER_PREFIX}" 2>/dev/null || true)"
    while IFS= read -r item; do
      if [ -n "${item}" ]; then
        echo "FAIL: residual labelled Docker network remains after teardown: ${item}" >&2
        found=1
      fi
    done <<< "${items}"
    items="$(docker network ls --format '{{.Name}}' 2>/dev/null || true)"
    while IFS= read -r item; do
      case "${item}" in
        "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}"-*)
          echo "FAIL: residual Docker network remains after teardown: ${item}" >&2
          found=1
          ;;
      esac
    done <<< "${items}"
  fi
  return "${found}"
}

CLEANUP_DONE=0
VERIFY_PASSED=0
cleanup() {
  local rc="$1" down_rc after_kc
  [ "${CLEANUP_DONE}" -eq 1 ] && return "${rc}"
  CLEANUP_DONE=1
  set +e
  "${SCRIPT_DIR}/down.sh" "${LAB}"
  down_rc=$?
  set -e
  if [ "${down_rc}" -ne 0 ]; then
    echo "FAIL: teardown (down.sh) failed with exit ${down_rc}" >&2
    rc=1
  fi
  rm -rf "${VERIFY_DIR}"
  if ! check_residual_resources; then
    rc=1
  fi
  after_kc="$(kc_state)"
  if [ "${after_kc}" != "${BEFORE_KC}" ]; then
    echo "FAIL: default user kubeconfig changed during verify" >&2
    rc=1
  fi
  if [ "${rc}" -eq 0 ] && [ "${VERIFY_PASSED}" -eq 1 ]; then
    echo "PASS: verify ${LAB} (starter failed, solution passed, isolated state cleaned)"
  fi
  exit "${rc}"
}
trap 'rc=$?; cleanup "$rc"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

dayzero_copy_dir "${LAB_DIR}/starter" "${VERIFY_DIR}/starter-work"
dayzero_copy_dir "${LAB_DIR}/solution" "${VERIFY_DIR}/solution-work"
if [ -f "${LAB_DIR}/NOTES.template.md" ]; then
  cp "${LAB_DIR}/NOTES.template.md" "${VERIFY_DIR}/starter-work/NOTES.md"
  cp "${LAB_DIR}/NOTES.template.md" "${VERIFY_DIR}/solution-work/NOTES.md"
fi

"${SCRIPT_DIR}/up.sh" "${LAB}"

set +e
DAYZERO_WORK_DIR="${VERIFY_DIR}/starter-work" "${SCRIPT_DIR}/check.sh" "${LAB}"
STARTER_RC=$?
set -e
[ "${STARTER_RC}" -ne 0 ] || die 1 "FAIL: starter unexpectedly passed acceptance tests for lab '${LAB}'"
echo "Phase A passed: starter failed acceptance tests as expected (exit ${STARTER_RC})."

if [ -x "${LAB_DIR}/env/reset.sh" ]; then
  "${LAB_DIR}/env/reset.sh"
elif [ "$(dayzero_lab_field "${LAB}" "verify_clean_reprovision")" = "true" ]; then
  "${SCRIPT_DIR}/down.sh" "${LAB}"
  "${SCRIPT_DIR}/up.sh" "${LAB}"
fi

if [ -x "${LAB_DIR}/solution/apply.sh" ]; then
  DAYZERO_WORK_DIR="${VERIFY_DIR}/solution-work" "${LAB_DIR}/solution/apply.sh"
fi
DAYZERO_WORK_DIR="${VERIFY_DIR}/solution-work" "${SCRIPT_DIR}/check.sh" "${LAB}"
VERIFY_PASSED=1
