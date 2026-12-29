#!/usr/bin/env bash
set -euo pipefail

# Reference apply script for Lab 18 (clusters-as-code).
# Runs OpenTofu init, validate, test, and apply using isolated state and kubeconfig.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_STATE_DIR and DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TOFU_STATE_DIR="${DAYZERO_STATE_DIR}/tofu"
mkdir -p "${TOFU_STATE_DIR}"
STATE_FILE="${TOFU_STATE_DIR}/terraform.tfstate"

if ! command -v tofu >/dev/null 2>&1; then
  echo "error: tofu binary not found on PATH" >&2
  exit 1
fi

WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"
cd "${WORK_DIR}"
tofu init -input=false -no-color >/dev/null
tofu validate -no-color >/dev/null
tofu test -no-color >/dev/null
tofu apply -auto-approve -input=false -no-color \
  -state="${STATE_FILE}" \
  -var="kubeconfig_path=${DAYZERO_KUBECONFIG}" >/dev/null
