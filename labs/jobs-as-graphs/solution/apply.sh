#!/usr/bin/env bash
set -euo pipefail

# Reference apply script for Lab 21 (jobs-as-graphs).
# Applies WorkflowTemplate and Argo Events EventBus/EventSource/Sensor and waits for readiness.

if [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/workflow-template.yaml" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/manifests/events-pipeline.yaml" >/dev/null

# Wait for JetStream EventBus, EventSource, and Sensor pods in namespace phoenix.
for _ in $(seq 1 60); do
  eb_ready="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix get statefulset -l eventbus-name=default -o jsonpath='{.items[0].status.readyReplicas}' 2>/dev/null || true)"
  es_ready="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix get deployment -l eventsource-name=phoenix-webhook -o jsonpath='{.items[0].status.readyReplicas}' 2>/dev/null || true)"
  sn_ready="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix get deployment -l sensor-name=phoenix-settlement-sensor -o jsonpath='{.items[0].status.readyReplicas}' 2>/dev/null || true)"
  if [ "${eb_ready}" = "1" ] && [ "${es_ready}" = "1" ] && [ "${sn_ready}" = "1" ]; then
    exit 0
  fi
  sleep 2
done

echo "error: Argo Events EventBus/EventSource/Sensor did not become ready in phoenix" >&2
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix get pods -o wide >&2 || true
exit 1
