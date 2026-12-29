#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 30 (tools-you-have-never-used).
# Dispatches on DAYZERO_ROUND/ROUND (1 or 2).

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

ROUND="${DAYZERO_ROUND:-${ROUND:-1}}"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

if [ "${ROUND}" = "1" ]; then
  echo "Round 1 starter: complete round1/gatekeeper/, round1/opa/, and round1/tekton/"
  exit 0
fi

echo "Round 2 starter: complete round2/mtls.yaml, round2/metric-template.yaml, and round2/canary.yaml"
