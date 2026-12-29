#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 25 (network-with-identity): single-node kind v1.36.4 cluster
# with disableDefaultCNI + kubeProxyMode: none, Cilium v1.20.6 (kube-proxy
# replacement, Hubble, Envoy L7 proxy) via Helm, and phoenix workloads.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
CILIUM_CHART_REPO="https://helm.cilium.io/"
CILIUM_VERSION="1.20.6"
CILIUM_IMAGE="quay.io/cilium/cilium:v1.20.6@sha256:1c74d06a0214bb81b427a4b1f975834664348aad8519b0a1b070b90a0db6fee7"
CILIUM_OPERATOR_IMAGE="quay.io/cilium/operator-generic:v1.20.6@sha256:f921e4fa5085f5b9f4d58778e41abe523c67ddc06903968c28554506fb37ad6c"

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
networking:
  disableDefaultCNI: true
  kubeProxyMode: none
nodes:
  - role: control-plane
    image: ${KIND_NODE_IMAGE}
EOF

if kind_cluster_exists "${DAYZERO_CLUSTER_PREFIX}"; then
  echo "Reusing existing kind cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind export kubeconfig --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${DAYZERO_KUBECONFIG}"
else
  echo "Creating kind cluster ${DAYZERO_CLUSTER_PREFIX} (no default CNI, kube-proxy disabled)"
  kind create cluster \
    --name "${DAYZERO_CLUSTER_PREFIX}" \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --config "${KIND_CONFIG}"
fi
chmod 600 "${DAYZERO_KUBECONFIG}"

CONTROL_PLANE_IP="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "${DAYZERO_CLUSTER_PREFIX}-control-plane")"
if [ -z "${CONTROL_PLANE_IP}" ]; then
  echo "error: failed to resolve control-plane IP for ${DAYZERO_CLUSTER_PREFIX}-control-plane" >&2
  exit 1
fi

CILIUM_TGZ="${DAYZERO_STATE_DIR}/helm/cilium-${CILIUM_VERSION}.tgz"
if [ ! -f "${CILIUM_TGZ}" ]; then
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull cilium \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --repo "${CILIUM_CHART_REPO}" \
    --version "${CILIUM_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
fi

echo "Installing Cilium v${CILIUM_VERSION} (eBPF kube-proxy replacement, Hubble, L7 Envoy)"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install cilium "${CILIUM_TGZ}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --namespace kube-system \
  --set "image.override=${CILIUM_IMAGE}" \
  --set "operator.image.override=${CILIUM_OPERATOR_IMAGE}" \
  --set "operator.replicas=1" \
  --set "ipam.mode=kubernetes" \
  --set "kubeProxyReplacement=true" \
  --set "k8sServiceHost=${CONTROL_PLANE_IP}" \
  --set "k8sServicePort=6443" \
  --set "hubble.enabled=true" \
  --set "hubble.relay.enabled=false" \
  --set "hubble.ui.enabled=false" \
  --set "envoy.enabled=true" >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kube-system rollout status daemonset/cilium --timeout=240s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kube-system rollout status deployment/cilium-operator --timeout=180s >/dev/null
if kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kube-system get daemonset cilium-envoy >/dev/null 2>&1; then
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kube-system rollout status daemonset/cilium-envoy --timeout=180s >/dev/null
fi
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kube-system rollout status deployment/coredns --timeout=120s >/dev/null

echo "Deploying phoenix workloads (phoenix-ledger, phoenix-checkout, phoenix-rogue)"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-ledger
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-ledger
  template:
    metadata:
      labels:
        app: phoenix-ledger
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: ledger
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              import json
              from http.server import BaseHTTPRequestHandler, HTTPServer
              class H(BaseHTTPRequestHandler):
                  def _reply(self, method):
                      body = json.dumps({"service": "phoenix-ledger", "method": method, "path": self.path}).encode()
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
  name: phoenix-ledger
  namespace: phoenix
spec:
  selector:
    app: phoenix-ledger
  ports:
    - name: http
      port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-checkout
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-checkout
  template:
    metadata:
      labels:
        app: phoenix-checkout
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: checkout
          image: ${PYTHON_IMAGE}
          command: ["python3", "-c", "import time; time.sleep(86400)"]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-rogue
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-rogue
  template:
    metadata:
      labels:
        app: phoenix-rogue
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: rogue
          image: ${PYTHON_IMAGE}
          command: ["python3", "-c", "import time; time.sleep(86400)"]
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-ledger --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-checkout --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-rogue --timeout=120s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Cilium v${CILIUM_VERSION}, Hubble, and phoenix workloads"
