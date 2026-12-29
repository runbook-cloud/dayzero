#!/usr/bin/env bash
set -euo pipefail

# Reference apply script for Lab 20 (one-request-many-signals).
# Updates otel-collector-config ConfigMap from config/collector.yaml and restarts otel-collector.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability create configmap otel-collector-config \
  --from-file=collector.yaml="${WORK_DIR}/config/collector.yaml" \
  --dry-run=client -o yaml | kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout restart deployment/otel-collector >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/otel-collector --timeout=120s >/dev/null
