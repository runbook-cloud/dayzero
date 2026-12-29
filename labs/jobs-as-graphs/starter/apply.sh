#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 21 (jobs-as-graphs).
# Applies manifests/workflow-template.yaml and manifests/events-pipeline.yaml when non-empty.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

for f in "${WORK_DIR}/manifests/workflow-template.yaml" "${WORK_DIR}/manifests/events-pipeline.yaml"; do
  if [ -f "${f}" ] && grep -E '^[[:space:]]*kind:' "${f}" >/dev/null 2>&1; then
    kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${f}" >/dev/null
  fi
done
