#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 30 (tools-you-have-never-used): two-round CNPE capstone.
#   ROUND=1 (default): OPA Gatekeeper v3.24.0 + Tekton Pipelines v1.20.0 (+ OPA container)
#   ROUND=2: Istio 1.32.2 + Flagger v1.45.0 + Prometheus v3.17.0 + phoenix-api

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

ROUND="${DAYZERO_ROUND:-${ROUND:-1}}"
if [ "${ROUND}" != "1" ] && [ "${ROUND}" != "2" ]; then
  echo "error: DAYZERO_ROUND/ROUND must be 1 or 2 (got ${ROUND})" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
GATEKEEPER_CHART_REPO="https://open-policy-agent.github.io/gatekeeper/charts"
GATEKEEPER_VERSION="3.24.0"
GATEKEEPER_IMAGE="docker.io/openpolicyagent/gatekeeper"
GATEKEEPER_TAG="v3.24.0@sha256:84facd953c4c6a26a479a0dcb834203503894d6f095ddb7ba333f9b9ba7584e8"
TEKTON_VERSION="v1.20.0"

ISTIO_CHART_REPO="https://blob.istio.io/istio-release/charts"
ISTIO_VERSION="1.32.2"
ISTIO_PILOT_IMAGE="docker.io/istio/pilot:1.32.2@sha256:4e01f68ed6978eb34384c30799a748f6b27f69201cb66e949e1dfef4486bcd9d"
ISTIO_PROXY_IMAGE="docker.io/istio/proxyv2:1.32.2@sha256:70a3c7ecfb675488d3466bcca2e0ed9594aafc46b487ac76e209f37ca3214024"
FLAGGER_CHART_REPO="https://flagger.app"
FLAGGER_VERSION="1.45.0"
FLAGGER_IMAGE="ghcr.io/fluxcd/flagger"
FLAGGER_TAG="1.45.0@sha256:15b372d35012f9ae450f9030bc82217369c0aee082ed5a5225830010cf972b2b"
PROM_IMAGE="docker.io/prom/prometheus:v3.17.0@sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data" "${DAYZERO_STATE_DIR}/tekton"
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
  echo "Reusing existing kind cluster ${DAYZERO_CLUSTER_PREFIX} (Round ${ROUND})"
  kind export kubeconfig --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${DAYZERO_KUBECONFIG}"
else
  echo "Creating kind cluster ${DAYZERO_CLUSTER_PREFIX} (Round ${ROUND})"
  kind create cluster \
    --name "${DAYZERO_CLUSTER_PREFIX}" \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --config "${KIND_CONFIG}" \
    --wait 120s
fi
chmod 600 "${DAYZERO_KUBECONFIG}"

if [ "${ROUND}" = "1" ]; then
  GK_TGZ="${DAYZERO_STATE_DIR}/helm/gatekeeper-${GATEKEEPER_VERSION}.tgz"
  if [ ! -f "${GK_TGZ}" ]; then
    KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull gatekeeper \
      --kubeconfig "${DAYZERO_KUBECONFIG}" \
      --repo "${GATEKEEPER_CHART_REPO}" \
      --version "${GATEKEEPER_VERSION}" \
      --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
  fi

  echo "Installing OPA Gatekeeper v${GATEKEEPER_VERSION}"
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install gatekeeper "${GK_TGZ}" \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --namespace gatekeeper-system \
    --create-namespace \
    --no-hooks \
    --set replicas=1 \
    --set audit.replicas=1 \
    --set "image.repository=${GATEKEEPER_IMAGE}" \
    --set "image.release=${GATEKEEPER_TAG}" \
    --set enableExternalData=false \
    --wait >/dev/null

  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n gatekeeper-system rollout status deployment/gatekeeper-controller-manager --timeout=180s >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n gatekeeper-system rollout status deployment/gatekeeper-audit --timeout=180s >/dev/null

  echo "Installing Tekton Pipelines ${TEKTON_VERSION}"
  TEKTON_YAML="${DAYZERO_STATE_DIR}/tekton/release.yaml"
  if [ ! -f "${TEKTON_YAML}" ]; then
    curl -fsSL -o "${TEKTON_YAML}" "https://infra.tekton.dev/tekton-releases/pipeline/previous/${TEKTON_VERSION}/release.yaml"
  fi
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f "${TEKTON_YAML}" >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n tekton-pipelines rollout status deployment/tekton-pipelines-controller --timeout=180s >/dev/null
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n tekton-pipelines rollout status deployment/tekton-pipelines-webhook --timeout=180s >/dev/null

  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
  labels:
    ledger.io/gatekeeper: enforced
EOF

  echo "Round 1 cluster ${DAYZERO_CLUSTER_PREFIX} ready with Gatekeeper v${GATEKEEPER_VERSION} and Tekton ${TEKTON_VERSION}"
  exit 0
fi

# Round 2: Istio 1.32.2 + Flagger v1.45.0 + Prometheus v3.17.0 + phoenix-api
BASE_TGZ="${DAYZERO_STATE_DIR}/helm/base-${ISTIO_VERSION}.tgz"
ISTIOD_TGZ="${DAYZERO_STATE_DIR}/helm/istiod-${ISTIO_VERSION}.tgz"
FLAGGER_TGZ="${DAYZERO_STATE_DIR}/helm/flagger-${FLAGGER_VERSION}.tgz"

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
if [ ! -f "${FLAGGER_TGZ}" ]; then
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull flagger \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --repo "${FLAGGER_CHART_REPO}" \
    --version "${FLAGGER_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
fi

echo "Installing Istio ${ISTIO_VERSION} (base + istiod)"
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
  --wait >/dev/null

echo "Installing Flagger v${FLAGGER_VERSION} (meshProvider=istio)"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install flagger "${FLAGGER_TGZ}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --namespace istio-system \
  --set meshProvider=istio \
  --set metricsServer=http://prometheus.monitoring.svc.cluster.local:9090 \
  --set "image.repository=${FLAGGER_IMAGE}" \
  --set "image.tag=${FLAGGER_TAG}" \
  --wait >/dev/null

echo "Deploying lightweight Prometheus v3.17.0 and meshed phoenix-api"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: monitoring
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
  namespace: monitoring
data:
  prometheus.yml: |
    global:
      scrape_interval: 5s
    scrape_configs:
      - job_name: prometheus
        static_configs:
          - targets: ["127.0.0.1:9090"]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prometheus
  namespace: monitoring
spec:
  replicas: 1
  selector:
    matchLabels:
      app: prometheus
  template:
    metadata:
      labels:
        app: prometheus
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: prometheus
          image: ${PROM_IMAGE}
          args:
            - "--config.file=/etc/prometheus/prometheus.yml"
            - "--storage.tsdb.retention.time=1h"
          ports:
            - containerPort: 9090
          volumeMounts:
            - name: config
              mountPath: /etc/prometheus
          readinessProbe:
            httpGet:
              path: /-/ready
              port: 9090
            initialDelaySeconds: 1
            periodSeconds: 2
      volumes:
        - name: config
          configMap:
            name: prometheus-config
---
apiVersion: v1
kind: Service
metadata:
  name: prometheus
  namespace: monitoring
spec:
  selector:
    app: prometheus
  ports:
    - port: 9090
      targetPort: 9090
---
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
  labels:
    istio-injection: enabled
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
      terminationGracePeriodSeconds: 2
      containers:
        - name: api
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              import os
              from http.server import BaseHTTPRequestHandler, HTTPServer
              VER = os.environ.get("APP_VERSION", "v1")
              class H(BaseHTTPRequestHandler):
                  def do_GET(self):
                      body = f'{{"service":"phoenix-api","version":"{VER}"}}'.encode()
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.send_header("Content-Length", str(len(body)))
                      self.end_headers()
                      self.wfile.write(body)
                  def log_message(self, *args): pass
              HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          env:
            - name: APP_VERSION
              value: "v1"
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /
              port: 8080
            initialDelaySeconds: 1
            periodSeconds: 2
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n monitoring rollout status deployment/prometheus --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-api --timeout=180s >/dev/null

echo "Round 2 cluster ${DAYZERO_CLUSTER_PREFIX} ready with Istio ${ISTIO_VERSION}, Flagger v${FLAGGER_VERSION}, and Prometheus v3.17.0"
