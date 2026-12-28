#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 5 (thousand-nodes): a single-node kind cluster running
# KWOK v0.8.0 (kwok.yaml + stage-fast.yaml) with pinned multi-arch digests.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
KWOK_VERSION="v0.8.0"
KWOK_IMAGE="registry.k8s.io/kwok/kwok:v0.8.0@sha256:6d25aa8fbdfe78845423160bf125b5513f9522e2770981f0945c2a250c2b26f0"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/kwok"
chmod 700 "${DAYZERO_STATE_DIR}"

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
    kubeadmConfigPatches:
      - |
        kind: ClusterConfiguration
        apiServer:
          extraArgs:
            max-requests-inflight: "800"
            max-mutating-requests-inflight: "400"
        controllerManager:
          extraArgs:
            kube-api-qps: "100"
            kube-api-burst: "200"
        scheduler:
          extraArgs:
            kube-api-qps: "100"
            kube-api-burst: "200"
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

echo "Installing KWOK ${KWOK_VERSION} (kwok.yaml + stage-fast.yaml)"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${KWOK_YAML}" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${STAGE_YAML}" >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kube-system rollout status deployment/kwok-controller --timeout=120s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} with KWOK ${KWOK_VERSION} is ready"
