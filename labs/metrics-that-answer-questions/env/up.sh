#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 19 (metrics-that-answer-questions): single-node kind cluster
# running Prometheus v3.17.0 (with kubernetes_sd_configs RBAC), Alertmanager
# v0.35.1, an in-cluster alert webhook sink, an instrumented phoenix-payments
# workload, and a custom wren-queue-exporter.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
PROM_IMAGE="docker.io/prom/prometheus:v3.17.0@sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c"
AM_IMAGE="docker.io/prom/alertmanager:v0.35.1@sha256:4e3d029e69c7f61dd53a2b31a3dc427a2b81736cffca185c0854075e07969e36"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache"
chmod 700 "${DAYZERO_STATE_DIR}"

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

echo "Deploying Prometheus v3.17.0, Alertmanager v0.35.1, phoenix-payments, and wren-queue-exporter"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: observability
---
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: prometheus
  namespace: observability
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: prometheus-sd
rules:
  - apiGroups: [""]
    resources: ["nodes", "services", "endpoints", "pods"]
    verbs: ["get", "list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: prometheus-sd
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: prometheus-sd
subjects:
  - kind: ServiceAccount
    name: prometheus
    namespace: observability
---
# Placeholder ConfigMaps (replaced by learner's apply.sh).
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
  namespace: observability
data:
  prometheus.yml: |
    global:
      scrape_interval: 15s
    scrape_configs: []
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-rules
  namespace: observability
data:
  rules.yml: |
    groups: []
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: alertmanager-config
  namespace: observability
data:
  alertmanager.yml: |
    route:
      receiver: default
    receivers:
      - name: default
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prometheus
  namespace: observability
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
      serviceAccountName: prometheus
      terminationGracePeriodSeconds: 2
      containers:
        - name: prometheus
          image: ${PROM_IMAGE}
          args:
            - --config.file=/etc/prometheus/prometheus.yml
            - --storage.tsdb.retention.time=2h
            - --web.enable-lifecycle
          ports:
            - containerPort: 9090
          volumeMounts:
            - name: cfg
              mountPath: /etc/prometheus
            - name: rules
              mountPath: /etc/prometheus/rules
      volumes:
        - name: cfg
          configMap:
            name: prometheus-config
        - name: rules
          configMap:
            name: prometheus-rules
---
apiVersion: v1
kind: Service
metadata:
  name: prometheus
  namespace: observability
spec:
  selector:
    app: prometheus
  ports:
    - port: 9090
      targetPort: 9090
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: alertmanager
  namespace: observability
spec:
  replicas: 1
  selector:
    matchLabels:
      app: alertmanager
  template:
    metadata:
      labels:
        app: alertmanager
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: alertmanager
          image: ${AM_IMAGE}
          args:
            - --config.file=/etc/alertmanager/alertmanager.yml
          ports:
            - containerPort: 9093
          volumeMounts:
            - name: cfg
              mountPath: /etc/alertmanager
      volumes:
        - name: cfg
          configMap:
            name: alertmanager-config
---
apiVersion: v1
kind: Service
metadata:
  name: alertmanager
  namespace: observability
spec:
  selector:
    app: alertmanager
  ports:
    - port: 9093
      targetPort: 9093
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: wren-alert-sink-app
  namespace: observability
data:
  sink.py: |
    import http.server, json, socketserver, threading
    lock = threading.Lock()
    alerts = []
    class H(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            n = int(self.headers.get("Content-Length", "0"))
            raw = self.rfile.read(n)
            try:
                payload = json.loads(raw.decode())
                with lock:
                    alerts.extend(payload.get("alerts", []))
            except Exception:
                pass
            self.send_response(200)
            self.end_headers()
        def do_GET(self):
            with lock:
                body = json.dumps({"alerts": alerts}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        def log_message(self, *args):
            return
    class S(socketserver.ThreadingMixIn, socketserver.TCPServer):
        allow_reuse_address = True
    S(("0.0.0.0", 9099), H).serve_forever()
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: wren-alert-sink
  namespace: observability
spec:
  replicas: 1
  selector:
    matchLabels:
      app: wren-alert-sink
  template:
    metadata:
      labels:
        app: wren-alert-sink
    spec:
      containers:
        - name: sink
          image: ${PYTHON_IMAGE}
          command: ["python3", "/app/sink.py"]
          ports:
            - containerPort: 9099
          volumeMounts:
            - name: app
              mountPath: /app
      volumes:
        - name: app
          configMap:
            name: wren-alert-sink-app
---
apiVersion: v1
kind: Service
metadata:
  name: wren-alert-sink
  namespace: observability
spec:
  selector:
    app: wren-alert-sink
  ports:
    - port: 9099
      targetPort: 9099
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-payments-metrics-app
  namespace: phoenix
data:
  server.py: |
    import http.server, socketserver, threading, time
    lock = threading.Lock()
    req_200 = 100
    req_500 = 2
    b_005 = 40
    b_010 = 75
    b_025 = 95
    b_050 = 100
    b_inf = 102
    dur_sum = 11.4
    queue_depth = 14
    def ticker():
        global req_200, req_500, b_005, b_010, b_025, b_050, b_inf, dur_sum, queue_depth
        i = 0
        while True:
            time.sleep(1)
            i += 1
            with lock:
                req_200 += 5
                b_005 += 2
                b_010 += 4
                b_025 += 5
                b_050 += 5
                b_inf += 5
                dur_sum += 0.45
                if i % 5 == 0:
                    req_500 += 1
                    b_inf += 1
                    dur_sum += 0.3
                queue_depth = 12 + (i % 7)
    threading.Thread(target=ticker, daemon=True).start()
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path != "/metrics":
                self.send_response(200)
                self.end_headers()
                return
            with lock:
                lines = [
                    "# HELP phoenix_http_requests_total Total HTTP requests handled.",
                    "# TYPE phoenix_http_requests_total counter",
                    f'phoenix_http_requests_total{{service="phoenix-payments",route="/checkout",code="200"}} {req_200}',
                    f'phoenix_http_requests_total{{service="phoenix-payments",route="/checkout",code="500"}} {req_500}',
                    "# HELP phoenix_http_request_duration_seconds HTTP request latency.",
                    "# TYPE phoenix_http_request_duration_seconds histogram",
                    f'phoenix_http_request_duration_seconds_bucket{{service="phoenix-payments",route="/checkout",le="0.05"}} {b_005}',
                    f'phoenix_http_request_duration_seconds_bucket{{service="phoenix-payments",route="/checkout",le="0.1"}} {b_010}',
                    f'phoenix_http_request_duration_seconds_bucket{{service="phoenix-payments",route="/checkout",le="0.25"}} {b_025}',
                    f'phoenix_http_request_duration_seconds_bucket{{service="phoenix-payments",route="/checkout",le="0.5"}} {b_050}',
                    f'phoenix_http_request_duration_seconds_bucket{{service="phoenix-payments",route="/checkout",le="+Inf"}} {b_inf}',
                    f'phoenix_http_request_duration_seconds_sum{{service="phoenix-payments",route="/checkout"}} {dur_sum:.2f}',
                    f'phoenix_http_request_duration_seconds_count{{service="phoenix-payments",route="/checkout"}} {b_inf}',
                    "# HELP phoenix_service_info Static metadata for vector matching.",
                    "# TYPE phoenix_service_info gauge",
                    'phoenix_service_info{service="phoenix-payments",owner="team-payments",tier="tier-0"} 1',
                    "# HELP phoenix_queue_depth Current pending checkout queue depth.",
                    "# TYPE phoenix_queue_depth gauge",
                    f'phoenix_queue_depth{{service="phoenix-payments"}} {queue_depth}',
                ]
            body = ("\n".join(lines) + "\n").encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/plain; version=0.0.4")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        def log_message(self, *args):
            return
    class S(socketserver.ThreadingMixIn, socketserver.TCPServer):
        allow_reuse_address = True
    S(("0.0.0.0", 8080), H).serve_forever()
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
      annotations:
        prometheus.io/scrape: "true"
        prometheus.io/port: "8080"
        prometheus.io/path: "/metrics"
    spec:
      containers:
        - name: payments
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
            name: phoenix-payments-metrics-app
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: wren-queue-exporter-app
  namespace: phoenix
data:
  exporter.py: |
    import http.server, socketserver
    METRICS = (
        "# HELP wren_exporter_up Exporter health status.\n"
        "# TYPE wren_exporter_up gauge\n"
        "wren_exporter_up 1\n"
        "# HELP wren_queue_lag_seconds Settlement queue lag in seconds.\n"
        "# TYPE wren_queue_lag_seconds gauge\n"
        'wren_queue_lag_seconds{queue="settlements"} 42\n'
    ).encode()
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.send_header("Content-Type", "text/plain; version=0.0.4")
            self.send_header("Content-Length", str(len(METRICS)))
            self.end_headers()
            self.wfile.write(METRICS)
        def log_message(self, *args):
            return
    class S(socketserver.ThreadingMixIn, socketserver.TCPServer):
        allow_reuse_address = True
    S(("0.0.0.0", 9101), H).serve_forever()
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: wren-queue-exporter
  namespace: phoenix
spec:
  replicas: 1
  selector:
    matchLabels:
      app: wren-queue-exporter
  template:
    metadata:
      labels:
        app: wren-queue-exporter
      annotations:
        prometheus.io/scrape: "true"
        prometheus.io/port: "9101"
        prometheus.io/path: "/metrics"
    spec:
      containers:
        - name: exporter
          image: ${PYTHON_IMAGE}
          command: ["python3", "/app/exporter.py"]
          ports:
            - containerPort: 9101
          volumeMounts:
            - name: app
              mountPath: /app
      volumes:
        - name: app
          configMap:
            name: wren-queue-exporter-app
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/prometheus --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/alertmanager --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/wren-alert-sink --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-payments --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/wren-queue-exporter --timeout=120s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Prometheus v3.17.0, Alertmanager v0.35.1, phoenix-payments, and wren-queue-exporter"
