#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 7 (slo-and-alerts): single-node kind cluster running
# phoenix-checkout (instrumented app), wren-alert-sink (webhook receiver),
# Prometheus v3.17.0, and Alertmanager v0.35.1 exposed on 127.0.0.1 ports.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
PROM_IMAGE="docker.io/prom/prometheus:v3.17.0@sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c"
AM_IMAGE="docker.io/prom/alertmanager:v0.35.1@sha256:4e3d029e69c7f61dd53a2b31a3dc427a2b81736cffca185c0854075e07969e36"
PYTHON_IMAGE="docker.io/library/python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache"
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

allocate_free_ports() {
  local count="$1"
  if [ -d "${DAYZERO_REPO_ROOT}/tools/practice" ]; then
    (cd "${DAYZERO_REPO_ROOT}/tools" && "${GO:-go}" run ./practice freeport "${count}")
    return 0
  fi
  python3 - "${count}" <<'PY'
import socket, sys
n = int(sys.argv[1])
socks, ports = [], []
try:
    for _ in range(n):
        s = socket.socket()
        s.bind(("127.0.0.1", 0))
        ports.append(s.getsockname()[1])
        socks.append(s)
finally:
    for s in socks:
        s.close()
for p in ports:
    print(p)
PY
}

PROM_PORT=""
AM_PORT=""
APP_PORT=""
SINK_PORT=""
if [ -f "${PORTS_FILE}" ]; then
  while IFS='=' read -r k v; do
    case "${k}" in
      PROM_PORT) PROM_PORT="${v}" ;;
      AM_PORT)   AM_PORT="${v}" ;;
      APP_PORT)  APP_PORT="${v}" ;;
      SINK_PORT) SINK_PORT="${v}" ;;
    esac
  done < "${PORTS_FILE}"
fi

if [ -z "${PROM_PORT}" ] || [ -z "${AM_PORT}" ] || [ -z "${APP_PORT}" ] || [ -z "${SINK_PORT}" ]; then
  PORTS=()
  while IFS= read -r p; do
    [ -n "${p}" ] && PORTS+=("${p}")
  done < <(allocate_free_ports 4)
  PROM_PORT="${PORTS[0]}"
  AM_PORT="${PORTS[1]}"
  APP_PORT="${PORTS[2]}"
  SINK_PORT="${PORTS[3]}"
  cat > "${PORTS_FILE}" <<EOF
PROM_PORT=${PROM_PORT}
AM_PORT=${AM_PORT}
APP_PORT=${APP_PORT}
SINK_PORT=${SINK_PORT}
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
      - containerPort: 30090
        hostPort: ${PROM_PORT}
        listenAddress: "127.0.0.1"
        protocol: TCP
      - containerPort: 30093
        hostPort: ${AM_PORT}
        listenAddress: "127.0.0.1"
        protocol: TCP
      - containerPort: 30080
        hostPort: ${APP_PORT}
        listenAddress: "127.0.0.1"
        protocol: TCP
      - containerPort: 30099
        hostPort: ${SINK_PORT}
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

echo "Deploying observability namespace, phoenix-checkout, wren-alert-sink, Prometheus, and Alertmanager"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: observability
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-checkout-code
  namespace: observability
data:
  server.py: |
    import json, os, random, secrets, threading, time
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
    from urllib.parse import parse_qs, urlparse

    lock = threading.Lock()
    error_rate = 0.0
    extra_latency_ms = 0
    buckets = [0.05, 0.1, 0.25, 0.5, 1.0]
    req_counts = {"200": 0, "500": 0}
    hist_buckets = {b: 0 for b in buckets}
    hist_inf = 0
    hist_sum = 0.0
    hist_count = 0

    def parse_traceparent(hdr):
        if hdr:
            parts = hdr.strip().split("-")
            if len(parts) == 4 and len(parts[1]) == 32 and len(parts[2]) == 16:
                return parts[1], parts[2]
        return secrets.token_hex(16), ""

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            pass

        def do_POST(self):
            global error_rate, extra_latency_ms
            parsed = urlparse(self.path)
            qs = parse_qs(parsed.query)
            if parsed.path == "/admin/error-rate":
                with lock:
                    error_rate = max(0.0, min(1.0, float(qs.get("rate", ["0"])[0])))
                self.send_response(200)
                self.end_headers()
                self.wfile.write(f"error_rate={error_rate}\n".encode())
                return
            if parsed.path == "/admin/latency":
                with lock:
                    extra_latency_ms = max(0, int(qs.get("ms", ["0"])[0]))
                self.send_response(200)
                self.end_headers()
                self.wfile.write(f"extra_latency_ms={extra_latency_ms}\n".encode())
                return
            self.send_response(404)
            self.end_headers()

        def do_GET(self):
            global hist_inf, hist_sum, hist_count
            parsed = urlparse(self.path)
            if parsed.path == "/healthz":
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b"ok\n")
                return
            if parsed.path == "/metrics":
                with lock:
                    lines = [
                        "# HELP phoenix_http_requests_total Total HTTP requests handled by phoenix-checkout.",
                        "# TYPE phoenix_http_requests_total counter",
                        f'phoenix_http_requests_total{{service="phoenix-checkout",route="/checkout",code="200"}} {req_counts["200"]}',
                        f'phoenix_http_requests_total{{service="phoenix-checkout",route="/checkout",code="500"}} {req_counts["500"]}',
                        "# HELP phoenix_http_request_duration_seconds HTTP request duration in seconds.",
                        "# TYPE phoenix_http_request_duration_seconds histogram",
                    ]
                    for b in buckets:
                        lines.append(f'phoenix_http_request_duration_seconds_bucket{{service="phoenix-checkout",route="/checkout",le="{b}"}} {hist_buckets[b]}')
                    lines.append(f'phoenix_http_request_duration_seconds_bucket{{service="phoenix-checkout",route="/checkout",le="+Inf"}} {hist_inf}')
                    lines.append(f'phoenix_http_request_duration_seconds_sum{{service="phoenix-checkout",route="/checkout"}} {hist_sum:.6f}')
                    lines.append(f'phoenix_http_request_duration_seconds_count{{service="phoenix-checkout",route="/checkout"}} {hist_count}')
                body = ("\n".join(lines) + "\n").encode()
                self.send_response(200)
                self.send_header("Content-Type", "text/plain; version=0.0.4")
                self.end_headers()
                self.wfile.write(body)
                return
            if parsed.path == "/checkout":
                start = time.monotonic()
                qs = parse_qs(parsed.query)
                trace_id, parent_span = parse_traceparent(self.headers.get("traceparent", ""))
                span_id = secrets.token_hex(8)
                with lock:
                    lat_ms = extra_latency_ms
                    err_r = error_rate
                if lat_ms > 0:
                    time.sleep(lat_ms / 1000.0)
                force_fail = qs.get("fail", ["0"])[0] == "1"
                code = 500 if (force_fail or (err_r > 0.0 and random.random() < err_r)) else 200
                dur = time.monotonic() - start
                with lock:
                    req_counts[str(code)] += 1
                    for b in buckets:
                        if dur <= b:
                            hist_buckets[b] += 1
                    hist_inf += 1
                    hist_sum += dur
                    hist_count += 1
                rec = {
                    "timestamp": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                    "level": "error" if code >= 500 else "info",
                    "service": "phoenix-checkout",
                    "trace_id": trace_id,
                    "span_id": span_id,
                    "parent_span_id": parent_span,
                    "http.route": "/checkout",
                    "http.status_code": code,
                    "duration_ms": round(dur * 1000.0, 2),
                }
                print(json.dumps(rec), flush=True)
                self.send_response(code)
                self.send_header("Content-Type", "application/json")
                self.send_header("traceparent", f"00-{trace_id}-{span_id}-01")
                self.end_headers()
                self.wfile.write(json.dumps({"status": "error" if code >= 500 else "ok", "trace_id": trace_id}).encode())
                return
            self.send_response(404)
            self.end_headers()

    ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: phoenix-checkout
  namespace: observability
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
      containers:
        - name: app
          image: ${PYTHON_IMAGE}
          command: ["python3", "/app/server.py"]
          ports:
            - containerPort: 8080
          volumeMounts:
            - name: code
              mountPath: /app
      volumes:
        - name: code
          configMap:
            name: phoenix-checkout-code
---
apiVersion: v1
kind: Service
metadata:
  name: phoenix-checkout
  namespace: observability
spec:
  type: NodePort
  selector:
    app: phoenix-checkout
  ports:
    - port: 8080
      targetPort: 8080
      nodePort: 30080
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: wren-alert-sink-code
  namespace: observability
data:
  sink.py: |
    import json, threading
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
    from urllib.parse import parse_qs, urlparse

    lock = threading.Lock()
    received = []

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            pass

        def do_POST(self):
            parsed = urlparse(self.path)
            if parsed.path == "/alerts":
                qs = parse_qs(parsed.query)
                length = int(self.headers.get("Content-Length", "0"))
                raw = self.rfile.read(length)
                payload = json.loads(raw.decode()) if raw else {}
                with lock:
                    received.append({"receiver_query": qs.get("receiver", [""])[0], "payload": payload})
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b"ok\n")
                return
            self.send_response(404)
            self.end_headers()

        def do_DELETE(self):
            if urlparse(self.path).path == "/alerts":
                with lock:
                    received.clear()
                self.send_response(200)
                self.end_headers()
                return
            self.send_response(404)
            self.end_headers()

        def do_GET(self):
            if urlparse(self.path).path == "/alerts":
                with lock:
                    body = json.dumps(received).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(body)
                return
            self.send_response(404)
            self.end_headers()

    ThreadingHTTPServer(("0.0.0.0", 9099), Handler).serve_forever()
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
            - name: code
              mountPath: /app
      volumes:
        - name: code
          configMap:
            name: wren-alert-sink-code
---
apiVersion: v1
kind: Service
metadata:
  name: wren-alert-sink
  namespace: observability
spec:
  type: NodePort
  selector:
    app: wren-alert-sink
  ports:
    - port: 9099
      targetPort: 9099
      nodePort: 30099
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
  namespace: observability
data:
  prometheus.yml: |
    global:
      scrape_interval: 15s
    scrape_configs:
      - job_name: prometheus
        static_configs:
          - targets: ["localhost:9090"]
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-rules
  namespace: observability
data:
  slo-rules.yml: |
    groups: []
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
      containers:
        - name: prometheus
          image: ${PROM_IMAGE}
          args:
            - --config.file=/etc/prometheus/prometheus.yml
            - --storage.tsdb.path=/prometheus
            - --storage.tsdb.retention.time=2h
            - --web.enable-lifecycle
          ports:
            - containerPort: 9090
          volumeMounts:
            - name: config
              mountPath: /etc/prometheus
            - name: rules
              mountPath: /etc/prometheus/rules
            - name: data
              mountPath: /prometheus
      volumes:
        - name: config
          configMap:
            name: prometheus-config
        - name: rules
          configMap:
            name: prometheus-rules
        - name: data
          emptyDir: {}
---
apiVersion: v1
kind: Service
metadata:
  name: prometheus
  namespace: observability
spec:
  type: NodePort
  selector:
    app: prometheus
  ports:
    - port: 9090
      targetPort: 9090
      nodePort: 30090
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
      containers:
        - name: alertmanager
          image: ${AM_IMAGE}
          args:
            - --config.file=/etc/alertmanager/alertmanager.yml
            - --storage.path=/alertmanager
          ports:
            - containerPort: 9093
          volumeMounts:
            - name: config
              mountPath: /etc/alertmanager
            - name: data
              mountPath: /alertmanager
      volumes:
        - name: config
          configMap:
            name: alertmanager-config
        - name: data
          emptyDir: {}
---
apiVersion: v1
kind: Service
metadata:
  name: alertmanager
  namespace: observability
spec:
  type: NodePort
  selector:
    app: alertmanager
  ports:
    - port: 9093
      targetPort: 9093
      nodePort: 30093
EOF

for dep in phoenix-checkout wren-alert-sink prometheus alertmanager; do
  kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status "deployment/${dep}" --timeout=120s >/dev/null
done

echo "Observability stack ready: Prometheus http://127.0.0.1:${PROM_PORT}, Alertmanager http://127.0.0.1:${AM_PORT}, phoenix-checkout http://127.0.0.1:${APP_PORT}, sink http://127.0.0.1:${SINK_PORT}"
