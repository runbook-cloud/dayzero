#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 10 (share-the-gpus): single-node kind cluster running
# KWOK v0.8.0 (4 simulated H100 GPU nodes, 2 GPUs each = 8 GPUs total)
# and Kueue v0.21.2 (OCI Helm chart 0.21.2, kueue.x-k8s.io/v1beta2).

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
KWOK_VERSION="v0.8.0"
KWOK_IMAGE="registry.k8s.io/kwok/kwok:v0.8.0@sha256:6d25aa8fbdfe78845423160bf125b5513f9522e2770981f0945c2a250c2b26f0"
KUEUE_CHART="oci://registry.k8s.io/kueue/charts/kueue"
KUEUE_VERSION="0.21.2"
KUEUE_TAG="v0.21.2@sha256:7df5b566a921c7ce1be9cc8813c424ea829f0cd9504d3a01d3e07d9cc7ee0d3d"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/kwok" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data"
chmod 700 "${DAYZERO_STATE_DIR}"

export HELM_CACHE_HOME="${DAYZERO_STATE_DIR}/helm/cache"
export HELM_CONFIG_HOME="${DAYZERO_STATE_DIR}/helm/config"
export HELM_DATA_HOME="${DAYZERO_STATE_DIR}/helm/data"
export KUBECACHEDIR="${DAYZERO_STATE_DIR}/kube-cache"

KIND_CONFIG="${DAYZERO_STATE_DIR}/kind-config.yaml"

kind_cluster_exists() {
  local target="$1"
  local existing
  while IFS= read -r existing; do
    if [ "${existing}" = "${target}" ]; then
      return 0
    fi
  done < <(kind get clusters 2>/dev/null || true)
  return 1
}

cat > "${KIND_CONFIG}" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    image: ${KIND_NODE_IMAGE}
EOF

if kind_cluster_exists "${DAYZERO_CLUSTER_PREFIX}"; then
  echo "Reusing existing kind cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind export kubeconfig --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${DAYZERO_KUBECONFIG}"
else
  echo "Creating kind cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind create cluster \
    --name "${DAYZERO_CLUSTER_PREFIX}" \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --config "${KIND_CONFIG}" \
    --wait 120s
fi
chmod 600 "${DAYZERO_KUBECONFIG}"

KWOK_YAML="${DAYZERO_STATE_DIR}/kwok/kwok.yaml"
STAGE_YAML="${DAYZERO_STATE_DIR}/kwok/stage-fast.yaml"
if [ ! -f "${KWOK_YAML}" ]; then
  curl -fsSL -o "${KWOK_YAML}.raw" "https://github.com/kubernetes-sigs/kwok/releases/download/${KWOK_VERSION}/kwok.yaml"
  sed "s|registry.k8s.io/kwok/kwok:${KWOK_VERSION}|${KWOK_IMAGE}|g" "${KWOK_YAML}.raw" > "${KWOK_YAML}"
  rm -f "${KWOK_YAML}.raw"
fi
if [ ! -f "${STAGE_YAML}" ]; then
  curl -fsSL -o "${STAGE_YAML}" "https://github.com/kubernetes-sigs/kwok/releases/download/${KWOK_VERSION}/stage-fast.yaml"
fi

echo "Installing KWOK ${KWOK_VERSION} and 4 simulated GPU nodes (8 GPUs total)"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${KWOK_YAML}" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${STAGE_YAML}" >/dev/null
# Keep simulated GPU training pods Running until preempted or deleted instead of auto-completing immediately.
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" delete stage pod-complete --ignore-not-found >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kube-system rollout status deployment/kwok-controller --timeout=120s >/dev/null

for idx in 1 2 3 4; do
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Node
metadata:
  name: kwok-gpu-${idx}
  annotations:
    kwok.x-k8s.io/node: fake
  labels:
    kubernetes.io/hostname: kwok-gpu-${idx}
    kubernetes.io/os: linux
    kubernetes.io/role: agent
    type: kwok
    gpu-pool: h100
spec:
  taints:
    - key: kwok.x-k8s.io/node
      value: fake
      effect: NoSchedule
status:
  allocatable:
    cpu: "16"
    memory: 64Gi
    pods: "110"
    nvidia.com/gpu: "2"
  capacity:
    cpu: "16"
    memory: 64Gi
    pods: "110"
    nvidia.com/gpu: "2"
  nodeInfo:
    architecture: amd64
    kubeProxyVersion: fake
    kubeletVersion: fake
    operatingSystem: linux
EOF
done

for _ in $(seq 1 30); do
  ready="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get nodes -l gpu-pool=h100 --no-headers 2>/dev/null | awk '$2 == "Ready" { c++ } END { print c + 0 }')"
  if [ "${ready}" -eq 4 ]; then
    break
  fi
  sleep 1
done

echo "Installing Kueue v${KUEUE_VERSION}"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install kueue "${KUEUE_CHART}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --version "${KUEUE_VERSION}" \
  --namespace kueue-system \
  --create-namespace \
  --set controllerManager.manager.image.repository=registry.k8s.io/kueue/kueue \
  --set "controllerManager.manager.image.tag=${KUEUE_TAG}" \
  --set "controllerManager.nodeSelector.kubernetes\\.io/hostname=${DAYZERO_CLUSTER_PREFIX}-control-plane" \
  --set controllerManager.manager.resources.requests.cpu=100m \
  --set controllerManager.manager.resources.requests.memory=128Mi >/dev/null

if ! kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kueue-system rollout status deployment/kueue-controller-manager --timeout=240s >/dev/null; then
  echo "error: kueue-controller-manager failed to become ready" >&2
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kueue-system get pods -o wide >&2 || true
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kueue-system describe pod -l control-plane=controller-manager >&2 || true
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kueue-system logs -l control-plane=controller-manager --tail=40 >&2 || true
  exit 1
fi

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with 4 simulated GPU nodes (8 GPUs) and Kueue v${KUEUE_VERSION}"
