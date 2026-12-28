#!/usr/bin/env bash
set -euo pipefail
# shellcheck source=scripts/lib.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

LAB="${1:-}"
dayzero_require_ready_lab "${LAB}"
dayzero_setup_env "${LAB}"

DAYZERO_WORK_DIR="${DAYZERO_WORK_DIR:-${DAYZERO_REPO_ROOT}/work/${LAB}}"
export DAYZERO_WORK_DIR
LAB_DIR="${DAYZERO_REPO_ROOT}/labs/${LAB}"

[ -d "${DAYZERO_WORK_DIR}" ] || die 2 "error: work/${LAB} does not exist. Run 'make start LAB=${LAB}' first."
[ -f "${DAYZERO_STATE_DIR}/ready" ] || die 2 "error: environment for '${LAB}' is not ready. Run 'make up LAB=${LAB}' first."

NEEDS_KIND="$(dayzero_lab_field "${LAB}" "needs.kind")"
NEEDS_VCLUSTER="$(dayzero_lab_field "${LAB}" "needs.vcluster")"
if [ "${NEEDS_KIND}" = "true" ] || [ "${NEEDS_VCLUSTER}" = "true" ]; then
  [ -f "${DAYZERO_KUBECONFIG}" ] || die 2 "error: kubeconfig missing at ${DAYZERO_KUBECONFIG}. Run 'make up LAB=${LAB}' first."
fi
if [ ! -f "${DAYZERO_KUBECONFIG}" ]; then
  DAYZERO_KUBECONFIG=""
  KUBECONFIG="/dev/null"
  export DAYZERO_KUBECONFIG KUBECONFIG
fi

TIMEOUT="$(dayzero_lab_field "${LAB}" "test_timeout")"
[ -d "${LAB_DIR}/acceptance" ] || die 1 "error: labs/${LAB}/acceptance is missing"

if [ -n "${TEST:-}" ]; then
  (cd "${LAB_DIR}/acceptance" && "${GO:-go}" test -v -count=1 -timeout "${TIMEOUT}" -run "${TEST}" ./...)
else
  (cd "${LAB_DIR}/acceptance" && "${GO:-go}" test -v -count=1 -timeout "${TIMEOUT}" ./...)
fi
