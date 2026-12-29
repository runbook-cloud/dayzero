#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 22 (two-ways-to-reconcile): single-node kind cluster running
# in-cluster Gitea v28.5.0-rootless, Argo CD v3.6.7 (10s reconciliation), and
# Flux v2.10.2 (source-controller + kustomize-controller) with pinned multi-arch digests.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
GITEA_IMAGE="docker.gitea.com/gitea:28.5.0-rootless@sha256:90653821ae0010ec43d8cc186521dc4a967f24c48b28cece3200468e5409da06"
ARGOCD_CHART_REPO="https://argoproj.github.io/argo-helm"
ARGOCD_CHART_VERSION="10.20.14"
ARGOCD_TAG="v3.6.7@sha256:a7a33ec4006a976e962585ba7333777e5c065ba92e7860b4d5f8a91f6e826910"
FLUX_VERSION="v2.10.2"
FLUX_SOURCE_IMAGE="ghcr.io/fluxcd/source-controller:v1.10.3@sha256:bd319b86a104e1e9ead3b72031f6c34effb667d05392e5ac6dda2b3ada53637d"
FLUX_KUST_IMAGE="ghcr.io/fluxcd/kustomize-controller:v1.10.3@sha256:1602681c9415de22d3dd9164b9e12713716e82856e1010c383b5f6dd3d5ccf4d"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data" "${DAYZERO_STATE_DIR}/flux"
chmod 700 "${DAYZERO_STATE_DIR}"

export HELM_CACHE_HOME="${DAYZERO_STATE_DIR}/helm/cache"
export HELM_CONFIG_HOME="${DAYZERO_STATE_DIR}/helm/config"
export HELM_DATA_HOME="${DAYZERO_STATE_DIR}/helm/data"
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

GIT_PORT=""
if [ -f "${PORTS_FILE}" ]; then
  while IFS='=' read -r k v; do
    [ "${k}" = "GIT_PORT" ] && GIT_PORT="${v}"
  done < "${PORTS_FILE}"
fi
if [ -z "${GIT_PORT}" ]; then
  GIT_PORT="$(allocate_free_port)"
  cat > "${PORTS_FILE}" <<EOF
GIT_PORT=${GIT_PORT}
GIT_USER=ledger
GIT_PASS=ledger-gitops-pass
GIT_REPO_URL=http://ledger:ledger-gitops-pass@127.0.0.1:${GIT_PORT}/ledger/phoenix-gitops.git
GIT_CLUSTER_URL=http://gitea.gitops-git.svc.cluster.local:3000/ledger/phoenix-gitops.git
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
      - containerPort: 30300
        hostPort: ${GIT_PORT}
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

echo "Deploying in-cluster Gitea v28.5.0-rootless Git server"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: gitops-git
---
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix-argocd
---
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix-flux
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: gitea
  namespace: gitops-git
spec:
  replicas: 1
  selector:
    matchLabels:
      app: gitea
  template:
    metadata:
      labels:
        app: gitea
    spec:
      containers:
        - name: gitea
          image: ${GITEA_IMAGE}
          ports:
            - containerPort: 3000
          env:
            - name: GITEA__database__DB_TYPE
              value: sqlite3
            - name: GITEA__database__PATH
              value: /var/lib/gitea/data/gitea.db
            - name: GITEA__security__INSTALL_LOCK
              value: "true"
            - name: GITEA__server__ROOT_URL
              value: "http://127.0.0.1:${GIT_PORT}/"
            - name: GITEA__service__DISABLE_REGISTRATION
              value: "false"
            - name: GITEA__repository__DEFAULT_BRANCH
              value: main
          readinessProbe:
            httpGet:
              path: /api/v1/version
              port: 3000
            initialDelaySeconds: 2
            periodSeconds: 2
---
apiVersion: v1
kind: Service
metadata:
  name: gitea
  namespace: gitops-git
spec:
  type: NodePort
  selector:
    app: gitea
  ports:
    - port: 3000
      targetPort: 3000
      nodePort: 30300
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n gitops-git rollout status deployment/gitea --timeout=120s >/dev/null

for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${GIT_PORT}/api/v1/version" >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

GITEA_POD="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n gitops-git get pod -l app=gitea -o jsonpath='{.items[0].metadata.name}')"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n gitops-git exec "${GITEA_POD}" -- \
  gitea admin user create --username ledger --password ledger-gitops-pass --email ledger@ledger.example --admin >/dev/null 2>&1 || true

curl -fsS -u "ledger:ledger-gitops-pass" -X POST \
  -H "Content-Type: application/json" \
  -d '{"name":"phoenix-gitops","private":false,"auto_init":false,"default_branch":"main"}' \
  "http://127.0.0.1:${GIT_PORT}/api/v1/user/repos" >/dev/null 2>&1 || true

CHART_TGZ="${DAYZERO_STATE_DIR}/helm/argo-cd-${ARGOCD_CHART_VERSION}.tgz"
if [ ! -f "${CHART_TGZ}" ]; then
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull argo-cd \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --repo "${ARGOCD_CHART_REPO}" \
    --version "${ARGOCD_CHART_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
fi

echo "Installing Argo CD v3.6.7 (non-HA, 10s reconciliation)"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install argocd "${CHART_TGZ}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --namespace argocd \
  --create-namespace \
  --set global.image.repository=quay.io/argoproj/argocd \
  --set "global.image.tag=${ARGOCD_TAG}" \
  --set dex.enabled=false \
  --set notifications.enabled=false \
  --set applicationSet.enabled=false \
  --set "configs.params.server\.insecure=true" \
  --set "configs.cm.timeout\.reconciliation=10s" >/dev/null

echo "Installing Flux ${FLUX_VERSION} (source-controller + kustomize-controller)"
FLUX_YAML="${DAYZERO_STATE_DIR}/flux/install.yaml"
if [ ! -f "${FLUX_YAML}" ]; then
  curl -fsSL -o "${FLUX_YAML}.raw" "https://github.com/fluxcd/flux2/releases/download/${FLUX_VERSION}/install.yaml"
  sed -e "s|ghcr.io/fluxcd/source-controller:v1.10.3|${FLUX_SOURCE_IMAGE}|g" \
      -e "s|ghcr.io/fluxcd/kustomize-controller:v1.10.3|${FLUX_KUST_IMAGE}|g" \
      -e "/--events-addr=/d" \
      "${FLUX_YAML}.raw" > "${FLUX_YAML}"
  rm -f "${FLUX_YAML}.raw"
fi
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${FLUX_YAML}" >/dev/null
# Remove unused Flux controllers to keep memory footprint lean.
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n flux-system delete deployment \
  helm-controller notification-controller image-automation-controller image-reflector-controller source-watcher \
  --ignore-not-found >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argocd rollout status deployment/argocd-server --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argocd rollout status deployment/argocd-repo-server --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argocd rollout status statefulset/argocd-application-controller --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n flux-system rollout status deployment/source-controller --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n flux-system rollout status deployment/kustomize-controller --timeout=180s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Gitea, Argo CD v3.6.7, and Flux ${FLUX_VERSION}"
