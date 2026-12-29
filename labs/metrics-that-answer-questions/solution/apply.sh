#!/usr/bin/env bash
set -euo pipefail

# Reference apply script for Lab 19 (metrics-that-answer-questions).
# Updates Prometheus and Alertmanager ConfigMaps from config/ and restarts both Deployments.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability create configmap prometheus-config \
  --from-file=prometheus.yml="${WORK_DIR}/config/prometheus.yml" \
  --dry-run=client -o yaml | kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability create configmap prometheus-rules \
  --from-file=rules.yml="${WORK_DIR}/config/rules.yml" \
  --dry-run=client -o yaml | kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability create configmap alertmanager-config \
  --from-file=alertmanager.yml="${WORK_DIR}/config/alertmanager.yml" \
  --dry-run=client -o yaml | kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout restart deployment/prometheus deployment/alertmanager >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/prometheus --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/alertmanager --timeout=120s >/dev/null
