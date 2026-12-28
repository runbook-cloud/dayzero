#!/usr/bin/env bash
set -euo pipefail
# shellcheck source=scripts/lib.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

LAB="${1:-}"
dayzero_require_ready_lab "${LAB}"
dayzero_setup_env "${LAB}"
dayzero_ensure_state_dir

LAB_DIR="${DAYZERO_REPO_ROOT}/labs/${LAB}"
NEEDS_DOCKER="$(dayzero_lab_field "${LAB}" "needs.docker")"
NEEDS_KIND="$(dayzero_lab_field "${LAB}" "needs.kind")"
NEEDS_LIMA="$(dayzero_lab_field "${LAB}" "needs.lima")"
NEEDS_RAM_GB="$(dayzero_lab_field "${LAB}" "needs.ram_gb")"
NEEDS_TOOLS="$(dayzero_lab_field "${LAB}" "needs.tools")"

if [ -n "${NEEDS_TOOLS}" ]; then
  IFS=' ' read -r -a tool_list <<< "${NEEDS_TOOLS}"
  for tool in "${tool_list[@]+"${tool_list[@]}"}"; do
    [ -z "${tool}" ] || command -v "${tool}" >/dev/null 2>&1 || die 2 "error: required tool '${tool}' not found on PATH"
  done
fi
if [ "${NEEDS_DOCKER}" = "true" ]; then
  if ! command -v docker >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
    die 2 "error: Docker daemon is required for lab '${LAB}' but is not reachable"
  fi
fi

RAM_INT="${NEEDS_RAM_GB%%.*}"
if [ -n "${RAM_INT}" ] && [ "${RAM_INT}" -ge 5 ] 2>/dev/null; then
  echo "Note: lab '${LAB}' uses about ${NEEDS_RAM_GB} GB of RAM."
  if [ "${NEEDS_LIMA}" = "true" ] && [ "${NEEDS_DOCKER}" = "false" ]; then
    echo "Note: on 16 GB macOS laptops, stop Docker Desktop before running Lima-only labs."
  fi
fi

if [ -x "${LAB_DIR}/env/up.sh" ]; then
  "${LAB_DIR}/env/up.sh"
elif [ "${NEEDS_DOCKER}" = "false" ] && [ "${NEEDS_KIND}" = "false" ] && [ "${NEEDS_LIMA}" = "false" ]; then
  echo "Lab '${LAB}' requires no cluster or VM."
else
  die 1 "error: labs/${LAB}/env/up.sh is missing or not executable"
fi

if [ -f "${DAYZERO_KUBECONFIG}" ]; then chmod 0600 "${DAYZERO_KUBECONFIG}"; fi
date -u +"%Y-%m-%dT%H:%M:%SZ" > "${DAYZERO_STATE_DIR}/ready"
echo "Environment ready for lab '${LAB}'."
if [ -f "${DAYZERO_KUBECONFIG}" ]; then echo "export KUBECONFIG=\"${DAYZERO_KUBECONFIG}\""; fi
