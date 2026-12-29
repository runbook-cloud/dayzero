#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 23 (trust-between-services): single-node kind cluster with
# Istio 1.32.2 (base + istiod Helm charts), meshed phoenix workloads, an
# unmeshed plaintext probe, and an in-cluster JWKS server backed by an
# ephemeral RSA keypair generated into DAYZERO_STATE_DIR.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
ISTIO_CHART_REPO="https://blob.istio.io/istio-release/charts"
ISTIO_VERSION="1.32.2"
ISTIO_PILOT_IMAGE="docker.io/istio/pilot:1.32.2@sha256:4e01f68ed6978eb34384c30799a748f6b27f69201cb66e949e1dfef4486bcd9d"
ISTIO_PROXY_IMAGE="docker.io/istio/proxyv2:1.32.2@sha256:70a3c7ecfb675488d3466bcca2e0ed9594aafc46b487ac76e209f37ca3214024"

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

if [ ! -f "${DAYZERO_STATE_DIR}/jwks.json" ] || [ ! -f "${DAYZERO_STATE_DIR}/valid.jwt" ]; then
  echo "Generating ephemeral RSA JWKS and test JWTs in state dir"
  "${GO:-go}" run "${SCRIPT_DIR}/gen_jwt.go" "${DAYZERO_STATE_DIR}"
fi

BASE_TGZ="${DAYZERO_STATE_DIR}/helm/base-${ISTIO_VERSION}.tgz"
ISTIOD_TGZ="${DAYZERO_STATE_DIR}/helm/istiod-${ISTIO_VERSION}.tgz"
if [ ! -f "${BASE_TGZ}" ]; then
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull base \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --repo "${ISTIO_CHART_REPO}" \
    --version "${ISTIO_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
fi
if [ ! -f "${ISTIOD_TGZ}" ]; then
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull istiod \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --repo "${ISTIO_CHART_REPO}" \
    --version "${ISTIO_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
fi

echo "Installing Istio ${ISTIO_VERSION} (base + istiod via Helm)"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install istio-base "${BASE_TGZ}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --namespace istio-system \
  --create-namespace \
  --wait >/dev/null

KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install istiod "${ISTIOD_TGZ}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --namespace istio-system \
  --set "pilot.image=${ISTIO_PILOT_IMAGE}" \
  --set "global.proxy.image=${ISTIO_PROXY_IMAGE}" \
  --set "global.proxy_init.image=${ISTIO_PROXY_IMAGE}" \
  --set "pilot.resources.requests.cpu=50m" \
  --set "pilot.resources.requests.memory=128Mi" \
  --set "global.proxy.resources.requests.cpu=10m" \
  --set "global.proxy.resources.requests.memory=48Mi" \
  --set "global.proxy.resources.limits.memory=192Mi" \
  --wait >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n istio-system rollout status deployment/istiod --timeout=180s >/dev/null

echo "Deploying phoenix meshed workloads and unmeshed probe + JWKS server"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
  labels:
    istio-injection: enabled
---
apiVersion: v1
kind: Namespace
metadata:
  name: unmeshed
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: phoenix-payments
  namespace: phoenix
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: phoenix-api
  namespace: phoenix
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: phoenix-viewer
  namespace: phoenix
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n unmeshed create configmap jwt-jwks \
  --from-file=jwks.json="${DAYZERO_STATE_DIR}/jwks.json" \
  --dry-run=client -o yaml | kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: apps/v1
kind: Deployment
metadata:
  name: jwks-server
  namespace: unmeshed
spec:
  replicas: 1
  selector:
    matchLabels:
      app: jwks-server
  template:
    metadata:
      labels:
        app: jwks-server
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: jwks
          image: ${PYTHON_IMAGE}
          command: ["python3", "-m", "http.server", "8080", "--directory", "/srv/jwks"]
          ports:
            - containerPort: 8080
          volumeMounts:
            - name: jwks
              mountPath: /srv/jwks
              readOnly: true
          readinessProbe:
            httpGet:
              path: /jwks.json
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
      volumes:
        - name: jwks
          configMap:
            name: jwt-jwks
---
apiVersion: v1
kind: Service
metadata:
  name: jwks-server
  namespace: unmeshed
spec:
  selector:
    app: jwks-server
  ports:
    - name: http
      port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: unmeshed-probe
  namespace: unmeshed
spec:
  replicas: 1
  selector:
    matchLabels:
      app: unmeshed-probe
  template:
    metadata:
      labels:
        app: unmeshed-probe
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: probe
          image: ${PYTHON_IMAGE}
          command: ["python3", "-c", "import time; time.sleep(86400)"]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-payments
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-payments
  template:
    metadata:
      labels:
        app: phoenix-payments
    spec:
      serviceAccountName: phoenix-payments
      terminationGracePeriodSeconds: 2
      containers:
        - name: payments
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              import json
              from http.server import BaseHTTPRequestHandler, HTTPServer
              class H(BaseHTTPRequestHandler):
                  def _reply(self, method):
                      body = json.dumps({"service": "phoenix-payments", "method": method, "path": self.path}).encode()
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(body)))
                      self.end_headers()
                      self.wfile.write(body)
                  def do_GET(self): self._reply("GET")
                  def do_POST(self): self._reply("POST")
                  def do_DELETE(self): self._reply("DELETE")
                  def log_message(self, *args): pass
              HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /healthz
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
---
apiVersion: v1
kind: Service
metadata:
  name: phoenix-payments
  namespace: phoenix
spec:
  selector:
    app: phoenix-payments
  ports:
    - name: http
      port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-api
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-api
  template:
    metadata:
      labels:
        app: phoenix-api
    spec:
      serviceAccountName: phoenix-api
      terminationGracePeriodSeconds: 2
      containers:
        - name: api
          image: ${PYTHON_IMAGE}
          command: ["python3", "-c", "import time; time.sleep(86400)"]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-viewer
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-viewer
  template:
    metadata:
      labels:
        app: phoenix-viewer
    spec:
      serviceAccountName: phoenix-viewer
      terminationGracePeriodSeconds: 2
      containers:
        - name: viewer
          image: ${PYTHON_IMAGE}
          command: ["python3", "-c", "import time; time.sleep(86400)"]
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n unmeshed rollout status deployment/jwks-server --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n unmeshed rollout status deployment/unmeshed-probe --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-payments --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-api --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-viewer --timeout=180s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Istio ${ISTIO_VERSION} and phoenix workloads"
