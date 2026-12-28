#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 8 (safe-canary): single-node kind cluster running
# Argo Rollouts v1.11.0 (Helm chart 2.44.2), Prometheus v3.17.0,
# phoenix-app-code ConfigMap, and phoenix-traffic-gen.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
PROM_IMAGE="docker.io/prom/prometheus:v3.17.0@sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"
ROLLOUTS_CHART_REPO="https://argoproj.github.io/argo-helm"
ROLLOUTS_CHART_VERSION="2.44.2"
ROLLOUTS_DIGEST="v1.11.0@sha256:33929dffd2f74bb328e16b0575c821a5afcee0c032465145b6ffd2ba491212fb"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data"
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

PROM_PORT=""
if [ -f "${PORTS_FILE}" ]; then
  while IFS='=' read -r k v; do
    [ "${k}" = "PROM_PORT" ] && PROM_PORT="${v}"
  done < "${PORTS_FILE}"
fi
if [ -z "${PROM_PORT}" ]; then
  PROM_PORT="$(allocate_free_port)"
  printf 'PROM_PORT=%s\n' "${PROM_PORT}" > "${PORTS_FILE}"
  chmod 600 "${PORTS_FILE}"
fi

cat > "${KIND_CONFIG}" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    image: ${KIND_NODE_IMAGE}
    extraPortMappings:
      - containerPort: 30090
        hostPort: ${PROM_PORT}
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

CHART_TGZ="${DAYZERO_STATE_DIR}/helm/argo-rollouts-${ROLLOUTS_CHART_VERSION}.tgz"
if [ ! -f "${CHART_TGZ}" ]; then
  echo "Pulling argo-rollouts chart ${ROLLOUTS_CHART_VERSION}"
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull argo-rollouts \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --repo "${ROLLOUTS_CHART_REPO}" \
    --version "${ROLLOUTS_CHART_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm"
fi

echo "Installing Argo Rollouts v1.11.0"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install argo-rollouts "${CHART_TGZ}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --namespace argo-rollouts \
  --create-namespace \
  --set controller.replicas=1 \
  --set controller.image.registry=quay.io \
  --set controller.image.repository=argoproj/argo-rollouts \
  --set "controller.image.tag=${ROLLOUTS_DIGEST}" \
  --set dashboard.enabled=false >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n argo-rollouts rollout status deployment/argo-rollouts --timeout=180s >/dev/null

echo "Deploying rollouts namespace, Prometheus, phoenix-app-code, and traffic generator"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: rollouts
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-app-code
  namespace: rollouts
data:
  server.py: |
    import json, os, random, threading
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

    lock = threading.Lock()
    app_name = os.environ.get("APP_NAME", "phoenix")
    app_ver = os.environ.get("APP_VERSION", "v1")
    err_rate = float(os.environ.get("ERROR_RATE", "0.0"))
    counts = {"200": 0, "500": 0}

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            pass

        def do_GET(self):
            if self.path == "/healthz":
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b"ok\n")
                return
            if self.path == "/metrics":
                with lock:
                    body = (
                        "# HELP phoenix_rollout_requests_total Total HTTP requests.\n"
                        "# TYPE phoenix_rollout_requests_total counter\n"
                        f'phoenix_rollout_requests_total{{app="{app_name}",version="{app_ver}",code="200"}} {counts["200"]}\n'
                        f'phoenix_rollout_requests_total{{app="{app_name}",version="{app_ver}",code="500"}} {counts["500"]}\n'
                    ).encode()
                self.send_response(200)
                self.send_header("Content-Type", "text/plain; version=0.0.4")
                self.end_headers()
                self.wfile.write(body)
                return
            code = 500 if (err_rate > 0.0 and random.random() < err_rate) else 200
            with lock:
                counts[str(code)] += 1
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"app": app_name, "version": app_ver, "code": code}).encode())

    ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
  namespace: rollouts
data:
  prometheus.yml: |
    global:
      scrape_interval: 2s
      evaluation_interval: 2s
    scrape_configs:
      - job_name: phoenix-canary-canary
        static_configs:
          - targets: ["phoenix-canary-canary.rollouts.svc.cluster.local:8080"]
      - job_name: phoenix-canary-stable
        static_configs:
          - targets: ["phoenix-canary-stable.rollouts.svc.cluster.local:8080"]
      - job_name: phoenix-bluegreen-preview
        static_configs:
          - targets: ["phoenix-bluegreen-preview.rollouts.svc.cluster.local:8080"]
      - job_name: phoenix-bluegreen-active
        static_configs:
          - targets: ["phoenix-bluegreen-active.rollouts.svc.cluster.local:8080"]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prometheus
  namespace: rollouts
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
      containers:
        - name: prometheus
          image: ${PROM_IMAGE}
          args:
            - --config.file=/etc/prometheus/prometheus.yml
            - --storage.tsdb.path=/prometheus
            - --storage.tsdb.retention.time=2h
          ports:
            - containerPort: 9090
          volumeMounts:
            - name: config
              mountPath: /etc/prometheus
            - name: data
              mountPath: /prometheus
      volumes:
        - name: config
          configMap:
            name: prometheus-config
        - name: data
          emptyDir: {}
---
apiVersion: v1
kind: Service
metadata:
  name: prometheus
  namespace: rollouts
spec:
  type: NodePort
  selector:
    app: prometheus
  ports:
    - port: 9090
      targetPort: 9090
      nodePort: 30090
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-traffic-gen
  namespace: rollouts
spec:
  replicas: 1
  selector:
    matchLabels:
      app: phoenix-traffic-gen
  template:
    metadata:
      labels:
        app: phoenix-traffic-gen
    spec:
      containers:
        - name: traffic
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              import time, urllib.request
              targets = [
                "http://phoenix-canary-canary.rollouts.svc.cluster.local:8080/",
                "http://phoenix-canary-stable.rollouts.svc.cluster.local:8080/",
                "http://phoenix-bluegreen-preview.rollouts.svc.cluster.local:8080/",
                "http://phoenix-bluegreen-active.rollouts.svc.cluster.local:8080/",
              ]
              while True:
                for u in targets:
                  try:
                    with urllib.request.urlopen(u, timeout=1) as r:
                      r.read()
                  except Exception:
                    pass
                time.sleep(0.2)
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n rollouts rollout status deployment/prometheus --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n rollouts rollout status deployment/phoenix-traffic-gen --timeout=120s >/dev/null

echo "Argo Rollouts + Prometheus ready (Prometheus: http://127.0.0.1:${PROM_PORT})"
