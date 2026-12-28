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

CLEANUP_DONE=0
cleanup() {
  local rc="$1" after_kc
  [ "${CLEANUP_DONE}" -eq 1 ] && return "${rc}"
  CLEANUP_DONE=1
  "${SCRIPT_DIR}/down.sh" "${LAB}" || true
  rm -rf "${VERIFY_DIR}"
  after_kc="$(kc_state)"
  if [ "${after_kc}" != "${BEFORE_KC}" ]; then
    echo "FAIL: default user kubeconfig changed during verify" >&2
    rc=1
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
echo "PASS: verify ${LAB} (starter failed, solution passed, isolated state cleaned)"
