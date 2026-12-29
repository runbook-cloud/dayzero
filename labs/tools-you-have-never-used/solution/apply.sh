#!/usr/bin/env bash
set -euo pipefail

# Apply Lab 30 (tools-you-have-never-used) solution for DAYZERO_ROUND (1 or 2).

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

ROUND="${DAYZERO_ROUND:-${ROUND:-1}}"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

if [ "${ROUND}" = "1" ]; then
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/round1/gatekeeper/template.yaml"
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" wait --for=condition=Established crd/k8sledgerlabels.constraints.gatekeeper.sh --timeout=60s >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/round1/gatekeeper/constraint.yaml"

  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix delete pipelinerun phoenix-ci-run --ignore-not-found >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/round1/tekton/pipeline.yaml"
  exit 0
fi

if [ "${ROUND}" = "2" ]; then
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/round2/mtls.yaml"
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/round2/metric-template.yaml"
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/round2/canary.yaml"
  exit 0
fi

echo "error: unsupported DAYZERO_ROUND=${ROUND}" >&2
exit 2
