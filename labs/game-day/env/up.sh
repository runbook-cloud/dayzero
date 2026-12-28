#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 12 (game-day): single-node kind cluster running Chaos Mesh v2.8.10
# and a deliberately degraded phoenix-payments / phoenix-ledger stack with hidden
# production faults for live incident triage, remediation, and chaos testing.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
CHAOS_MESH_VERSION="2.8.10"
CHAOS_MESH_TAG="v2.8.10@sha256:1aacc737658ad6155038d4d67f8f869fde6187065034020f1da908c0f3edad10"
CHAOS_DAEMON_TAG="v2.8.10@sha256:b1811ec6d08776391962fff1169c399e41cfdea26fa1782cd45645af0253ec1a"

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

echo "Installing Chaos Mesh v${CHAOS_MESH_VERSION}"
helm repo add chaos-mesh https://charts.chaos-mesh.org --force-update >/dev/null
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install chaos-mesh chaos-mesh/chaos-mesh \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --version "${CHAOS_MESH_VERSION}" \
  --namespace chaos-mesh \
  --create-namespace \
  --set chaosDaemon.runtime=containerd \
  --set chaosDaemon.socketPath=/run/containerd/containerd.sock \
  --set dashboard.create=false \
  --set dnsServer.create=false \
  --set controllerManager.replicaCount=1 \
  --set "controllerManager.image.tag=${CHAOS_MESH_TAG}" \
  --set "chaosDaemon.image.tag=${CHAOS_DAEMON_TAG}" >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n chaos-mesh rollout status deployment/chaos-controller-manager --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n chaos-mesh rollout status daemonset/chaos-daemon --timeout=180s >/dev/null

echo "Deploying degraded phoenix stack with live hidden faults"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-ledger-app
  namespace: phoenix
data:
  server.py: |
    import http.server, socketserver
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path in ("/healthz", "/ledger"):
                body = b"ledger-ok\n"
                self.send_response(200)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
            else:
                self.send_response(404)
                self.end_headers()
        def log_message(self, *args):
            return
    class S(socketserver.ThreadingMixIn, socketserver.TCPServer):
        allow_reuse_address = True
    S(("0.0.0.0", 8080), H).serve_forever()
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-payments-app
  namespace: phoenix
data:
  server.py: |
    import http.server, os, socketserver, urllib.request
    LEDGER_URL = os.environ.get("LEDGER_URL", "")
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path == "/healthz":
                body = b"payments-ok\n"
                self.send_response(200)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
            elif self.path == "/checkout":
                try:
                    with urllib.request.urlopen(LEDGER_URL, timeout=1.5) as resp:
                        if resp.status == 200:
                            body = b"checkout-ok\n"
                            self.send_response(200)
                            self.send_header("Content-Length", str(len(body)))
                            self.end_headers()
                            self.wfile.write(body)
                            return
                except Exception as e:
                    body = ("ledger error: " + str(e) + "\n").encode()
                    self.send_response(503)
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                    return
                self.send_response(503)
                self.end_headers()
            else:
                self.send_response(404)
                self.end_headers()
        def log_message(self, *args):
            return
    class S(socketserver.ThreadingMixIn, socketserver.TCPServer):
        allow_reuse_address = True
    S(("0.0.0.0", 8080), H).serve_forever()
---
# Hidden Fault #2: misconfigured LEDGER_URL points to a non-existent Service name.
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-payments-config
  namespace: phoenix
data:
  LEDGER_URL: "http://phoenix-ledger-wrong:8080/ledger"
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
      containers:
        - name: ledger
          image: ${PYTHON_IMAGE}
          command: ["python3", "/app/server.py"]
          ports:
            - containerPort: 8080
          volumeMounts:
            - name: app
              mountPath: /app
      volumes:
        - name: app
          configMap:
            name: phoenix-ledger-app
---
# Hidden Fault #1: broken Service selector leaves phoenix-ledger with zero endpoints.
apiVersion: v1
kind: Service
metadata:
  name: phoenix-ledger
  namespace: phoenix
spec:
  selector:
    app: phoenix-ledger-v1
  ports:
    - port: 8080
      targetPort: 8080
---
# Hidden Fault #3: single replica, no readiness/liveness probes, no PDB.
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
      terminationGracePeriodSeconds: 2
      containers:
        - name: payments
          image: ${PYTHON_IMAGE}
          command: ["python3", "/app/server.py"]
          envFrom:
            - configMapRef:
                name: phoenix-payments-config
          ports:
            - containerPort: 8080
          volumeMounts:
            - name: app
              mountPath: /app
      volumes:
        - name: app
          configMap:
            name: phoenix-payments-app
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
    - port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: wren-probe
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: wren-probe
  template:
    metadata:
      labels:
        app: wren-probe
    spec:
      containers:
        - name: probe
          image: ${PYTHON_IMAGE}
          command: ["sleep", "infinity"]
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-ledger --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-payments --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/wren-probe --timeout=120s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Chaos Mesh v${CHAOS_MESH_VERSION} and degraded phoenix stack"
