#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 27 (rules-that-enforce-themselves).
# Complete the Kyverno CEL policies in policies/ and unit tests in cli-tests/.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/policies/"
