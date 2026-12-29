#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 28 (portal-for-developers): single-node kind v1.37.0 cluster
# with a dynamically allocated loopback NodePort (30707 -> PORTAL_PORT) and
# namespace wren-portal for deploying the containerized TypeScript Backstage
# developer portal.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache"
chmod 700 "${DAYZERO_STATE_DIR}"
export KUBECACHEDIR="${DAYZERO_STATE_DIR}/kube-cache"

PORTS_FILE="${DAYZERO_STATE_DIR}/ports.env"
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

allocate_free_port() {
  if [ -d "${DAYZERO_REPO_ROOT}/tools/practice" ]; then
    (cd "${DAYZERO_REPO_ROOT}/tools" && "${GO:-go}" run ./practice freeport 1)
    return 0
  fi
  python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()'
}

PORTAL_PORT=""
if [ -f "${PORTS_FILE}" ]; then
  while IFS='=' read -r k v; do
    [ "${k}" = "PORTAL_PORT" ] && PORTAL_PORT="${v}"
  done < "${PORTS_FILE}"
fi
if [ -z "${PORTAL_PORT}" ]; then
  PORTAL_PORT="$(allocate_free_port)"
  cat > "${PORTS_FILE}" <<EOF
PORTAL_PORT=${PORTAL_PORT}
PORTAL_URL=http://127.0.0.1:${PORTAL_PORT}
EOF
  chmod 600 "${PORTS_FILE}"
fi

cat > "${KIND_CONFIG}" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    image: ${KIND_NODE_IMAGE}
    extraPortMappings:
      - containerPort: 30707
        hostPort: ${PORTAL_PORT}
        listenAddress: "127.0.0.1"
        protocol: TCP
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

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: wren-portal
EOF

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready for wren-portal at http://127.0.0.1:${PORTAL_PORT}"
