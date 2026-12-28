#!/usr/bin/env bash
# Shared Bash 3.2 helpers for dayzero lifecycle scripts.

DAYZERO_REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
export DAYZERO_REPO_ROOT

die() { echo "$2" >&2; exit "$1"; }

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    die 1 "error: neither sha256sum nor shasum found on PATH"
  fi
}

dayzero_mktemp_dir() { mktemp -d "${TMPDIR:-/tmp}/${1:-dayzero}.XXXXXX"; }

dayzero_copy_dir() { mkdir -p "$2" && cp -Rp "${1}/." "${2}/"; }

dayzero_lab_field() {
  (cd "${DAYZERO_REPO_ROOT}/tools" && "${GO:-go}" run ./list -labs-dir "${DAYZERO_REPO_ROOT}/labs" -query "$1" -field "$2")
}

dayzero_require_known_lab() {
  case "$1" in
    ""|*[^a-z0-9-]*|-*|*-) die 2 "error: invalid lab name '$1'" ;;
  esac
  [ -f "${DAYZERO_REPO_ROOT}/labs/$1/lab.yaml" ] || die 2 "error: unknown lab '$1'. Run 'make list' to see available labs."
}

dayzero_require_ready_lab() {
  local status
  dayzero_require_known_lab "$1"
  status="$(dayzero_lab_field "$1" "status")"
  [ "${status}" = "ready" ] || die 2 "error: lab '$1' is ${status} (not ready yet). Run 'make list STATUS=ready' to see ready labs."
}

dayzero_setup_env() {
  local kube_dir="${HOME}/.kube" # dayzero:kubeconfig-guard
  unset KUBECONFIG KUBECACHEDIR
  DAYZERO_LAB="$1"
  DAYZERO_ROUND="${DAYZERO_ROUND:-${ROUND:-}}"
  DAYZERO_CLUSTER_PREFIX="${DAYZERO_CLUSTER_PREFIX:-dayzero-$1}"
  DAYZERO_STATE_DIR="${DAYZERO_STATE_DIR:-${DAYZERO_REPO_ROOT}/.state/$1}"
  DAYZERO_KUBECONFIG="${DAYZERO_KUBECONFIG:-${DAYZERO_STATE_DIR}/kubeconfig}"
  case "${DAYZERO_KUBECONFIG}" in
    "${kube_dir}"|"${kube_dir}"/*) die 2 "error: refusing kubeconfig path inside user kube directory" ;;
  esac
  KUBECONFIG="${DAYZERO_KUBECONFIG}"
  KUBECACHEDIR="${DAYZERO_STATE_DIR}/kube-cache"
  export DAYZERO_LAB DAYZERO_ROUND DAYZERO_CLUSTER_PREFIX DAYZERO_STATE_DIR DAYZERO_KUBECONFIG KUBECONFIG KUBECACHEDIR
}

dayzero_ensure_state_dir() {
  mkdir -p "${DAYZERO_STATE_DIR}" "${KUBECACHEDIR}"
  chmod 0700 "${DAYZERO_STATE_DIR}" "${KUBECACHEDIR}"
  if [ -f "${DAYZERO_KUBECONFIG}" ]; then chmod 0600 "${DAYZERO_KUBECONFIG}"; fi
}

dayzero_alloc_ports() {
  (cd "${DAYZERO_REPO_ROOT}/tools" && "${GO:-go}" run ./practice freeport "$1")
}
