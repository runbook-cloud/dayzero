#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 29 (self-service-platform): single-node kind v1.37.0 cluster
# with Kubernetes API audit logging, in-cluster Gitea v28.5.0-rootless, Flux
# v2.10.2 (source-controller + kustomize-controller), and 5 injected platform
# faults in namespace platform-ops for the CNPA/CNPE break-fix drill.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
GITEA_IMAGE="docker.gitea.com/gitea:28.5.0-rootless@sha256:90653821ae0010ec43d8cc186521dc4a967f24c48b28cece3200468e5409da06"
FLUX_VERSION="v2.10.2"
FLUX_SOURCE_IMAGE="ghcr.io/fluxcd/source-controller:v1.10.3@sha256:bd319b86a104e1e9ead3b72031f6c34effb667d05392e5ac6dda2b3ada53637d"
FLUX_KUST_IMAGE="ghcr.io/fluxcd/kustomize-controller:v1.10.3@sha256:1602681c9415de22d3dd9164b9e12713716e82856e1010c383b5f6dd3d5ccf4d"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/flux"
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
GIT_REPO_URL=http://ledger:ledger-platform-pass@127.0.0.1:${GIT_PORT}/ledger/platform-gitops.git
GIT_CLUSTER_URL=http://gitea.platform-git.svc.cluster.local:3000/ledger/platform-gitops.git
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
    extraMounts:
      - hostPath: ${SCRIPT_DIR}/audit-policy.yaml
        containerPath: /etc/kubernetes/audit/policy.yaml
        readOnly: true
    kubeadmConfigPatches:
      - |
        kind: ClusterConfiguration
        apiServer:
          extraArgs:
            audit-policy-file: /etc/kubernetes/audit/policy.yaml
            audit-log-path: /var/log/kubernetes/audit/audit.log
            audit-log-maxage: "1"
            audit-log-maxbackup: "1"
            audit-log-maxsize: "10"
          extraVolumes:
            - name: audit-policy
              hostPath: /etc/kubernetes/audit/policy.yaml
              mountPath: /etc/kubernetes/audit/policy.yaml
              readOnly: true
              pathType: File
            - name: audit-log
              hostPath: /var/log/kubernetes/audit
              mountPath: /var/log/kubernetes/audit
              readOnly: false
              pathType: DirectoryOrCreate
EOF

if kind_cluster_exists "${DAYZERO_CLUSTER_PREFIX}"; then
  echo "Reusing existing kind cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind export kubeconfig --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${DAYZERO_KUBECONFIG}"
else
  echo "Creating kind cluster ${DAYZERO_CLUSTER_PREFIX} with API audit logging"
  kind create cluster \
    --name "${DAYZERO_CLUSTER_PREFIX}" \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --config "${KIND_CONFIG}" \
    --wait 120s
fi
chmod 600 "${DAYZERO_KUBECONFIG}"

echo "Deploying in-cluster Gitea v28.5.0-rootless"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: platform-git
---
apiVersion: v1
kind: Namespace
metadata:
  name: platform-ops
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: gitea
  namespace: platform-git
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
  namespace: platform-git
spec:
  type: NodePort
  selector:
    app: gitea
  ports:
    - port: 3000
      targetPort: 3000
      nodePort: 30300
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n platform-git rollout status deployment/gitea --timeout=120s >/dev/null

for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${GIT_PORT}/api/v1/version" >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

GITEA_POD="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n platform-git get pod -l app=gitea -o jsonpath='{.items[0].metadata.name}')"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n platform-git exec "${GITEA_POD}" -- \
  gitea admin user create --username ledger --password ledger-platform-pass --email ledger@ledger.example --admin >/dev/null 2>&1 || true

curl -fsS -u "ledger:ledger-platform-pass" -X POST \
  -H "Content-Type: application/json" \
  -d '{"name":"platform-gitops","private":false,"auto_init":false,"default_branch":"main"}' \
  "http://127.0.0.1:${GIT_PORT}/api/v1/user/repos" >/dev/null 2>&1 || true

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
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n flux-system delete deployment \
  helm-controller notification-controller image-automation-controller image-reflector-controller source-watcher \
  --ignore-not-found >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n flux-system rollout status deployment/source-controller --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n flux-system rollout status deployment/kustomize-controller --timeout=180s >/dev/null

echo "Injecting 5 platform faults into platform-ops and flux-system"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: apps/v1
kind: Deployment
metadata:
  name: platform-probe
  namespace: platform-ops
spec:
  replicas: 1
  selector:
    matchLabels:
      app: platform-probe
  template:
    metadata:
      labels:
        app: platform-probe
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: probe
          image: ${PYTHON_IMAGE}
          command: ["python3", "-c", "import time; time.sleep(86400)"]
---
# Fault 2: references missing ConfigMap billing-config
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-billing
  namespace: platform-ops
spec:
  replicas: 2
  selector:
    matchLabels:
      app: phoenix-billing
  template:
    metadata:
      labels:
        app: phoenix-billing
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: billing
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              import os
              from http.server import BaseHTTPRequestHandler, HTTPServer
              MODE = os.environ.get("BILLING_MODE", "unknown")
              class H(BaseHTTPRequestHandler):
                  def do_GET(self):
                      body = f'{{"service":"phoenix-billing","mode":"{MODE}"}}'.encode()
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(body)))
                      self.end_headers()
                      self.wfile.write(body)
                  def log_message(self, *args): pass
              HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          envFrom:
            - configMapRef:
                name: billing-config
          ports:
            - containerPort: 8080
          resources:
            requests:
              cpu: 20m
              memory: 32Mi
          readinessProbe:
            httpGet:
              path: /
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
---
# Fault 1: broken Service selector (phoenix-billing-wrong)
apiVersion: v1
kind: Service
metadata:
  name: phoenix-billing
  namespace: platform-ops
spec:
  selector:
    app: phoenix-billing-wrong
  ports:
    - port: 8080
      targetPort: 8080
---
# Fault 3: deny-all ingress NetworkPolicy blocking platform-probe
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: block-all-billing
  namespace: platform-ops
spec:
  podSelector:
    matchLabels:
      app: phoenix-billing
  policyTypes:
    - Ingress
---
# Fault 4: PDB minAvailable=3 with only 2 replicas (blocks disruptions)
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: phoenix-billing-pdb
  namespace: platform-ops
spec:
  minAvailable: 3
  selector:
    matchLabels:
      app: phoenix-billing
---
# Fault 5: suspended Flux Kustomization
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata:
  name: platform-gitops
  namespace: flux-system
spec:
  interval: 10s
  url: http://gitea.platform-git.svc.cluster.local:3000/ledger/platform-gitops.git
  ref:
    branch: main
---
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: platform-baseline
  namespace: flux-system
spec:
  interval: 10s
  path: ./baseline
  prune: true
  suspend: true
  sourceRef:
    kind: GitRepository
    name: platform-gitops
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n platform-ops rollout status deployment/platform-probe --timeout=120s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with API audit logging, Flux, Gitea, and 5 injected faults"
