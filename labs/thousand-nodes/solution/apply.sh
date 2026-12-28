#!/usr/bin/env bash
set -euo pipefail

# Provision 1,000 KWOK nodes, a 200-replica phoenix-scale Deployment,
# API Priority and Fairness guardrails, and write scale-report.json.

if [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_KUBECONFIG and DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PAUSE_IMAGE="registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a"
NODE_COUNT=1000
WORK_DIR="${DAYZERO_WORK_DIR:-${SCRIPT_DIR}}"

echo "Creating ledger-scale namespace, ServiceAccount, and APF guardrails"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<'EOF' >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: ledger-scale
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: wren-scale-client
  namespace: ledger-scale
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${WORK_DIR}/config/apf.yaml" >/dev/null

echo "Registering ${NODE_COUNT} KWOK nodes in 4 parallel batches"
BATCH_DIR="${DAYZERO_STATE_DIR}/kwok-nodes"
rm -rf "${BATCH_DIR}"
mkdir -p "${BATCH_DIR}"

generate_batch() {
  local start="$1"
  local end="$2"
  local out="$3"
  awk -v s="${start}" -v e="${end}" 'BEGIN {
    for (i = s; i <= e; i++) {
      name = sprintf("kwok-node-%04d", i)
      printf "---\n"
      printf "apiVersion: v1\n"
      printf "kind: Node\n"
      printf "metadata:\n"
      printf "  name: %s\n", name
      printf "  annotations:\n"
      printf "    kwok.x-k8s.io/node: fake\n"
      printf "  labels:\n"
      printf "    kubernetes.io/hostname: %s\n", name
      printf "    kubernetes.io/os: linux\n"
      printf "    kubernetes.io/role: agent\n"
      printf "    type: kwok\n"
      printf "spec:\n"
      printf "  taints:\n"
      printf "    - key: kwok.x-k8s.io/node\n"
      printf "      value: fake\n"
      printf "      effect: NoSchedule\n"
      printf "status:\n"
      printf "  allocatable:\n"
      printf "    cpu: \"8\"\n"
      printf "    memory: 16Gi\n"
      printf "    pods: \"110\"\n"
      printf "  capacity:\n"
      printf "    cpu: \"8\"\n"
      printf "    memory: 16Gi\n"
      printf "    pods: \"110\"\n"
      printf "  nodeInfo:\n"
      printf "    architecture: amd64\n"
      printf "    kubeProxyVersion: fake\n"
      printf "    kubeletVersion: fake\n"
      printf "    operatingSystem: linux\n"
    }
  }' > "${out}"
}

generate_batch 1 250 "${BATCH_DIR}/b1.yaml"
generate_batch 251 500 "${BATCH_DIR}/b2.yaml"
generate_batch 501 750 "${BATCH_DIR}/b3.yaml"
generate_batch 751 1000 "${BATCH_DIR}/b4.yaml"

apply_batch() {
  local file="$1"
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply --server-side --force-conflicts -f "${file}" >/dev/null
}

apply_batch "${BATCH_DIR}/b1.yaml" &
P1=$!
apply_batch "${BATCH_DIR}/b2.yaml" &
P2=$!
apply_batch "${BATCH_DIR}/b3.yaml" &
P3=$!
apply_batch "${BATCH_DIR}/b4.yaml" &
P4=$!
wait "${P1}"
wait "${P2}"
wait "${P3}"
wait "${P4}"

echo "Waiting for all ${NODE_COUNT} KWOK nodes to report Ready"
ready_nodes=0
for _ in $(seq 1 60); do
  ready_nodes="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get nodes -l type=kwok --no-headers 2>/dev/null | awk '$2 == "Ready" { c++ } END { print c + 0 }')"
  if [ "${ready_nodes}" -ge "${NODE_COUNT}" ]; then
    break
  fi
  sleep 2
done
if [ "${ready_nodes}" -lt "${NODE_COUNT}" ]; then
  echo "error: expected ${NODE_COUNT} Ready KWOK nodes, got ${ready_nodes}" >&2
  exit 1
fi

echo "Deploying 200-replica phoenix-scale workload onto KWOK nodes"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-scale
  namespace: ledger-scale
spec:
  replicas: 200
  selector:
    matchLabels:
      app: phoenix-scale
  template:
    metadata:
      labels:
        app: phoenix-scale
    spec:
      nodeSelector:
        type: kwok
      tolerations:
        - key: kwok.x-k8s.io/node
          operator: Exists
          effect: NoSchedule
      containers:
        - name: pause
          image: ${PAUSE_IMAGE}
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n ledger-scale rollout status deployment/phoenix-scale --timeout=180s >/dev/null

echo "Measuring quorum LIST vs watch-cache LIST latency and scraping /metrics"
now_ms() {
  python3 -c 'import time; print(int(time.time()*1000))'
}

t0="$(now_ms)"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get --raw "/api/v1/nodes" >/dev/null
t1="$(now_ms)"
quorum_list_ms=$((t1 - t0))

t2="$(now_ms)"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get --raw "/api/v1/nodes?resourceVersion=0" >/dev/null
t3="$(now_ms)"
cached_list_ms=$((t3 - t2))

METRICS_FILE="${DAYZERO_STATE_DIR}/apiserver.metrics"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get --raw /metrics > "${METRICS_FILE}"

inflight="$(awk '/^apiserver_current_inflight_requests\{/ { sum += $2 } END { printf "%d", sum + 0 }' "${METRICS_FILE}")"
req_total="$(awk '/^apiserver_request_total\{/ { sum += $2 } END { printf "%d", sum + 0 }' "${METRICS_FILE}")"
scale_pods_ready="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n ledger-scale get deployment phoenix-scale -o jsonpath='{.status.readyReplicas}')"

cat > "${DAYZERO_STATE_DIR}/scale-report.json" <<EOF
{
  "kwok_nodes_ready": ${ready_nodes},
  "scale_pods_ready": ${scale_pods_ready:-0},
  "quorum_list_ms": ${quorum_list_ms},
  "cached_list_ms": ${cached_list_ms},
  "apiserver_inflight_requests": ${inflight},
  "apiserver_requests_total": ${req_total:-0},
  "apf_priority_level": "wren-scale-guard"
}
EOF
chmod 600 "${DAYZERO_STATE_DIR}/scale-report.json"
cat "${DAYZERO_STATE_DIR}/scale-report.json"
