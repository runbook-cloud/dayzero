#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 14 (commit-to-cluster): single-node kind cluster connected to an
# isolated local OCI registry container plus Kyverno v1.20.0 (admission controller)
# configured to verify Cosign image signatures against the local registry.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
REGISTRY_IMAGE="docker.io/library/registry:2.8.3@sha256:a3d8aaa63ed8681a604f1dea0aa03f100d5895b6a58ace528858a7b332415373"
KYVERNO_CHART_VERSION="3.10.0"
KYVERNO_TAG="v1.20.0@sha256:9de49c5416ea536f00a205527197ac048abdf32c5a75d633cd9afff8928f359d"
KYVERNO_PRE_TAG="v1.20.0@sha256:339067e083430e0c97007541bef9cfdbac89bee13f7228772c77ae8aead14b8b"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data" "${DAYZERO_STATE_DIR}/artifacts" "${DAYZERO_STATE_DIR}/keys"
chmod 700 "${DAYZERO_STATE_DIR}"

export HELM_CACHE_HOME="${DAYZERO_STATE_DIR}/helm/cache"
export HELM_CONFIG_HOME="${DAYZERO_STATE_DIR}/helm/config"
export HELM_DATA_HOME="${DAYZERO_STATE_DIR}/helm/data"
export KUBECACHEDIR="${DAYZERO_STATE_DIR}/kube-cache"

REG_NAME="${DAYZERO_CLUSTER_PREFIX}-registry"
REG_ENV="${DAYZERO_STATE_DIR}/registry.env"

find_free_port() {
  python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()'
}

if docker inspect "${REG_NAME}" >/dev/null 2>&1; then
  REG_PORT="$(docker port "${REG_NAME}" 5000/tcp | head -n 1 | awk -F: '{print $NF}')"
  echo "Reusing existing local OCI registry ${REG_NAME} on 127.0.0.1:${REG_PORT}"
else
  REG_PORT="$(find_free_port)"
  echo "Starting local OCI registry ${REG_NAME} on 127.0.0.1:${REG_PORT}"
  docker run -d --restart=always --name "${REG_NAME}" -p "127.0.0.1:${REG_PORT}:5000" "${REGISTRY_IMAGE}" >/dev/null
fi

cat > "${REG_ENV}" <<EOF
REG_NAME=${REG_NAME}
REG_PORT=${REG_PORT}
REG_HOST_ADDR=127.0.0.1:${REG_PORT}
REG_CLUSTER_ADDR=${REG_NAME}:5000
EOF
chmod 600 "${REG_ENV}"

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
containerdConfigPatches:
- |-
  [plugins."io.containerd.grpc.v1.cri".registry]
    config_path = "/etc/containerd/certs.d"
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

# Connect the registry container to the kind Docker network so both containerd and Kyverno resolve it.
if [ "$(docker inspect -f '{{json .NetworkSettings.Networks.kind}}' "${REG_NAME}")" = "null" ]; then
  docker network connect kind "${REG_NAME}"
fi

# Configure containerd inside the kind node to pull HTTP images from ${REG_NAME}:5000.
docker exec "${DAYZERO_CLUSTER_PREFIX}-control-plane" bash -c "
  mkdir -p '/etc/containerd/certs.d/${REG_NAME}:5000'
  cat > '/etc/containerd/certs.d/${REG_NAME}:5000/hosts.toml' <<'HOSTSEOF'
server = \"http://${REG_NAME}:5000\"

[host.\"http://${REG_NAME}:5000\"]
  capabilities = [\"pull\", \"resolve\"]
  skip_verify = true
HOSTSEOF
"

echo "Installing Kyverno v1.20.0 (chart ${KYVERNO_CHART_VERSION})"
helm repo add kyverno https://kyverno.github.io/kyverno/ --force-update >/dev/null
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install kyverno kyverno/kyverno \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --version "${KYVERNO_CHART_VERSION}" \
  --namespace kyverno \
  --create-namespace \
  --set admissionController.replicas=1 \
  --set backgroundController.enabled=false \
  --set cleanupController.enabled=false \
  --set reportsController.enabled=false \
  --set features.registryClient.allowInsecure=true \
  --set "admissionController.container.image.tag=${KYVERNO_TAG}" \
  --set "admissionController.initContainer.image.tag=${KYVERNO_PRE_TAG}" >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kyverno rollout status deployment/kyverno-admission-controller --timeout=180s >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" create namespace phoenix --dry-run=client -o yaml | \
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with local OCI registry ${REG_NAME}:5000 (host 127.0.0.1:${REG_PORT}) and Kyverno v1.20.0"
