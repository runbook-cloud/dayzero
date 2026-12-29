#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 24 (traffic-under-control): single-node kind cluster with
# Istio 1.32.2 (base + istiod Helm charts, REGISTRY_ONLY outbound policy,
# DNS capture + auto-allocate), meshed phoenix v1/v2 + flaky + caller workloads,
# and an unmeshed external-mock partner service.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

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
  --set "meshConfig.outboundTrafficPolicy.mode=REGISTRY_ONLY" \
  --set-string "meshConfig.defaultConfig.proxyMetadata.ISTIO_META_DNS_CAPTURE=true" \
  --set-string "meshConfig.defaultConfig.proxyMetadata.ISTIO_META_DNS_AUTO_ALLOCATE=true" \
  --set "pilot.resources.requests.cpu=50m" \
  --set "pilot.resources.requests.memory=128Mi" \
  --set "global.proxy.resources.requests.cpu=10m" \
  --set "global.proxy.resources.requests.memory=48Mi" \
  --set "global.proxy.resources.limits.memory=192Mi" \
  --wait >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n istio-system rollout status deployment/istiod --timeout=180s >/dev/null

echo "Deploying phoenix workloads and external-mock partner service"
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
  name: external-mock
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-checkout-v1
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-checkout
      version: v1
  template:
    metadata:
      labels:
        app: phoenix-checkout
        version: v1
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: checkout
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              from http.server import BaseHTTPRequestHandler, HTTPServer
              BODY = b'{"service":"phoenix-checkout","version":"v1"}'
              class H(BaseHTTPRequestHandler):
                  def do_GET(self):
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(BODY)))
                      self.end_headers()
                      self.wfile.write(BODY)
                  def log_message(self, *args): pass
              HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-checkout-v2
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-checkout
      version: v2
  template:
    metadata:
      labels:
        app: phoenix-checkout
        version: v2
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: checkout
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              from http.server import BaseHTTPRequestHandler, HTTPServer
              BODY = b'{"service":"phoenix-checkout","version":"v2"}'
              class H(BaseHTTPRequestHandler):
                  def do_GET(self):
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(BODY)))
                      self.end_headers()
                      self.wfile.write(BODY)
                  def log_message(self, *args): pass
              HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
---
apiVersion: v1
kind: Service
metadata:
  name: phoenix-checkout
  namespace: phoenix
spec:
  selector:
    app: phoenix-checkout
  ports:
    - name: http
      port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-flaky-ok
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-flaky
      health: ok
  template:
    metadata:
      labels:
        app: phoenix-flaky
        health: ok
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: flaky
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              from http.server import BaseHTTPRequestHandler, HTTPServer
              BODY = b'{"status":"ok"}'
              class H(BaseHTTPRequestHandler):
                  def do_GET(self):
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(BODY)))
                      self.end_headers()
                      self.wfile.write(BODY)
                  def log_message(self, *args): pass
              HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-flaky-bad
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-flaky
      health: bad
  template:
    metadata:
      labels:
        app: phoenix-flaky
        health: bad
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: flaky
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              from http.server import BaseHTTPRequestHandler, HTTPServer
              class H(BaseHTTPRequestHandler):
                  def do_GET(self):
                      if self.path == "/healthz":
                          self.send_response(200)
                          self.send_header("Content-Length", "2")
                          self.end_headers()
                          self.wfile.write(b"ok")
                          return
                      body = b'{"status":"error"}'
                      self.send_response(503)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(body)))
                      self.end_headers()
                      self.wfile.write(body)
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
  name: phoenix-flaky
  namespace: phoenix
spec:
  selector:
    app: phoenix-flaky
  ports:
    - name: http
      port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-caller
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-caller
  template:
    metadata:
      labels:
        app: phoenix-caller
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: caller
          image: ${PYTHON_IMAGE}
          command: ["python3", "-c", "import time; time.sleep(86400)"]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: partner-api
  namespace: external-mock
spec:
  replicas: 1
  selector:
    matchLabels:
      app: partner-api
  template:
    metadata:
      labels:
        app: partner-api
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: partner
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              from http.server import BaseHTTPRequestHandler, HTTPServer
              BODY = b'{"partner":"ledger-clearing"}'
              class H(BaseHTTPRequestHandler):
                  def do_GET(self):
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(BODY)))
                      self.end_headers()
                      self.wfile.write(BODY)
                  def log_message(self, *args): pass
              HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
---
apiVersion: v1
kind: Service
metadata:
  name: partner-api
  namespace: external-mock
spec:
  selector:
    app: partner-api
  ports:
    - name: http
      port: 8080
      targetPort: 8080
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n external-mock rollout status deployment/partner-api --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-checkout-v1 --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-checkout-v2 --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-flaky-ok --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-flaky-bad --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-caller --timeout=180s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Istio ${ISTIO_VERSION} and traffic lab workloads"
