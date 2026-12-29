#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 21 (jobs-as-graphs): single-node kind cluster running
# Argo Workflows v4.1.8 (chart 2.0.23, server disabled) and Argo Events v1.9.14
# (chart 2.5.1), plus namespace phoenix and phoenix-workflow-sa RBAC.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
WF_CTRL_TAG="v4.1.8@sha256:87c01c73eb277bc16cf84ce24e3acbbbbaa16aa32be614ecad4bc2f8de803e51"
WF_EXEC_TAG="v4.1.8@sha256:b041871f5110d3233f95ccb5e69b3226e19cfad99f7e7d8745285a331efc29ee"
EVENTS_TAG="v1.9.14@sha256:99df82daf0bce5428184144b8a5a06949c3f0fcb94433671fb0163379afaa6d8"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data"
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

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" create namespace phoenix --dry-run=client -o yaml | \
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - >/dev/null

helm repo add argo https://argoproj.github.io/argo-helm --force-update >/dev/null

echo "Installing Argo Workflows v4.1.8"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install argo-workflows argo/argo-workflows \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --version 2.0.23 \
  --namespace argo \
  --create-namespace \
  --set server.enabled=false \
  --set "controller.image.tag=${WF_CTRL_TAG}" \
  --set "executor.image.tag=${WF_EXEC_TAG}" \
  --set "controller.workflowNamespaces={argo,phoenix}" >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argo rollout status deployment/argo-workflows-workflow-controller --timeout=180s >/dev/null

echo "Installing Argo Events v1.9.14"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install argo-events argo/argo-events \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --version 2.5.1 \
  --namespace argo-events \
  --create-namespace \
  --set "global.image.tag=${EVENTS_TAG}" >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argo-events rollout status deployment/argo-events-controller-manager --timeout=180s >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<'EOF' >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: phoenix-workflow-sa
  namespace: phoenix
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: phoenix-workflow-role
  namespace: phoenix
rules:
  - apiGroups: ["argoproj.io"]
    resources: ["workflows", "workflowtemplates", "workflowtaskresults"]
    verbs: ["create", "get", "list", "watch", "patch", "update"]
  - apiGroups: [""]
    resources: ["pods", "pods/log"]
    verbs: ["get", "list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: phoenix-workflow-rb
  namespace: phoenix
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: phoenix-workflow-role
subjects:
  - kind: ServiceAccount
    name: phoenix-workflow-sa
    namespace: phoenix
EOF

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Argo Workflows v4.1.8 and Argo Events v1.9.14"
