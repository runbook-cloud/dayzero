#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 20 (one-request-many-signals): single-node kind cluster running
# OpenTelemetry Collector Contrib v0.167.0, an OTLP/HTTP JSON sink (wren-otlp-sink),
# and two W3C-traceparent-correlated services (phoenix-api -> phoenix-payments).

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
OTEL_IMAGE="docker.io/otel/opentelemetry-collector-contrib:0.167.0@sha256:f563e1c93442c64c14b6922c9ec92ef611b74af509987e17014e685d64f2b8d0"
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

echo "Deploying OpenTelemetry Collector v0.167.0, wren-otlp-sink, phoenix-api, and phoenix-payments"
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
# Minimal placeholder collector config (replaced by learner's apply.sh).
apiVersion: v1
kind: ConfigMap
metadata:
  name: otel-collector-config
  namespace: observability
data:
  collector.yaml: |
    receivers:
      otlp:
        protocols:
          http:
            endpoint: 0.0.0.0:4318
    exporters:
      debug: {}
    service:
      pipelines:
        traces:
          receivers: [otlp]
          exporters: [debug]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: otel-collector
  namespace: observability
spec:
  replicas: 1
  selector:
    matchLabels:
      app: otel-collector
  template:
    metadata:
      labels:
        app: otel-collector
    spec:
      terminationGracePeriodSeconds: 2
      containers:
        - name: collector
          image: ${OTEL_IMAGE}
          args: ["--config=/etc/otel/collector.yaml"]
          ports:
            - name: otlp-grpc
              containerPort: 4317
            - name: otlp-http
              containerPort: 4318
            - name: health
              containerPort: 13133
          volumeMounts:
            - name: cfg
              mountPath: /etc/otel
      volumes:
        - name: cfg
          configMap:
            name: otel-collector-config
---
apiVersion: v1
kind: Service
metadata:
  name: otel-collector
  namespace: observability
spec:
  selector:
    app: otel-collector
  ports:
    - name: otlp-grpc
      port: 4317
      targetPort: 4317
    - name: otlp-http
      port: 4318
      targetPort: 4318
    - name: health
      port: 13133
      targetPort: 13133
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: wren-otlp-sink-app
  namespace: observability
data:
  sink.py: |
    import gzip, http.server, json, socketserver, threading
    lock = threading.Lock()
    store = {"traces": [], "metrics": [], "logs": []}
    class H(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            n = int(self.headers.get("Content-Length", "0"))
            raw = self.rfile.read(n)
            if self.headers.get("Content-Encoding") == "gzip":
                raw = gzip.decompress(raw)
            try:
                payload = json.loads(raw.decode())
            except Exception:
                payload = {}
            with lock:
                if self.path.endswith("/v1/traces"):
                    store["traces"].append(payload)
                elif self.path.endswith("/v1/metrics"):
                    store["metrics"].append(payload)
                elif self.path.endswith("/v1/logs"):
                    store["logs"].append(payload)
            body = b"{}"
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        def do_GET(self):
            with lock:
                body = json.dumps(store).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        def log_message(self, *args):
            return
    class S(socketserver.ThreadingMixIn, socketserver.TCPServer):
        allow_reuse_address = True
    S(("0.0.0.0", 4318), H).serve_forever()
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: wren-otlp-sink
  namespace: observability
spec:
  replicas: 1
  selector:
    matchLabels:
      app: wren-otlp-sink
  template:
    metadata:
      labels:
        app: wren-otlp-sink
    spec:
      containers:
        - name: sink
          image: ${PYTHON_IMAGE}
          command: ["python3", "/app/sink.py"]
          ports:
            - containerPort: 4318
          volumeMounts:
            - name: app
              mountPath: /app
      volumes:
        - name: app
          configMap:
            name: wren-otlp-sink-app
---
apiVersion: v1
kind: Service
metadata:
  name: wren-otlp-sink
  namespace: observability
spec:
  selector:
    app: wren-otlp-sink
  ports:
    - port: 4318
      targetPort: 4318
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-payments-otel-app
  namespace: phoenix
data:
  server.py: |
    import http.server, json, os, socketserver, time, urllib.request
    OTLP = "http://otel-collector.observability.svc.cluster.local:4318"
    def emit(path, payload):
        data = json.dumps(payload).encode()
        for _ in range(3):
            req = urllib.request.Request(OTLP + path, data=data, headers={"Content-Type": "application/json"}, method="POST")
            try:
                with urllib.request.urlopen(req, timeout=2.0) as r:
                    r.read()
                return
            except Exception:
                time.sleep(0.3)
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            tp = self.headers.get("traceparent", "")
            parts = tp.split("-")
            trace_id = parts[1] if len(parts) == 4 else os.urandom(16).hex()
            parent_span_id = parts[2] if len(parts) == 4 else ""
            span_id = os.urandom(8).hex()
            now_ns = str(time.time_ns())
            emit("/v1/traces", {
                "resourceSpans": [{
                    "resource": {"attributes": [{"key": "service.name", "value": {"stringValue": "phoenix-payments"}}]},
                    "scopeSpans": [{
                        "scope": {"name": "phoenix-payments"},
                        "spans": [{
                            "traceId": trace_id,
                            "spanId": span_id,
                            "parentSpanId": parent_span_id,
                            "name": "GET /charge",
                            "kind": 2,
                            "startTimeUnixNano": now_ns,
                            "endTimeUnixNano": str(time.time_ns()),
                            "attributes": [
                                {"key": "http.request.method", "value": {"stringValue": "GET"}},
                                {"key": "customer.email", "value": {"stringValue": "alice@example.com"}}
                            ]
                        }]
                    }]
                }]
            })
            body = b'{"charged":true}\n'
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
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
            name: phoenix-payments-otel-app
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
apiVersion: v1
kind: ConfigMap
metadata:
  name: phoenix-api-otel-app
  namespace: phoenix
data:
  server.py: |
    import http.server, json, os, socketserver, time, urllib.request
    OTLP = "http://otel-collector.observability.svc.cluster.local:4318"
    PAYMENTS = "http://phoenix-payments.phoenix.svc.cluster.local:8080/charge"
    def emit(path, payload):
        data = json.dumps(payload).encode()
        for _ in range(3):
            req = urllib.request.Request(OTLP + path, data=data, headers={"Content-Type": "application/json"}, method="POST")
            try:
                with urllib.request.urlopen(req, timeout=2.0) as r:
                    r.read()
                return
            except Exception:
                time.sleep(0.3)
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            trace_id = os.urandom(16).hex()
            span_id = os.urandom(8).hex()
            start_ns = str(time.time_ns())
            tp = f"00-{trace_id}-{span_id}-01"
            try:
                req = urllib.request.Request(PAYMENTS, headers={"traceparent": tp})
                with urllib.request.urlopen(req, timeout=3.0) as r:
                    r.read()
            except Exception:
                pass
            end_ns = str(time.time_ns())
            res = {"attributes": [{"key": "service.name", "value": {"stringValue": "phoenix-api"}}]}
            emit("/v1/traces", {
                "resourceSpans": [{
                    "resource": res,
                    "scopeSpans": [{
                        "scope": {"name": "phoenix-api"},
                        "spans": [{
                            "traceId": trace_id,
                            "spanId": span_id,
                            "name": "GET /checkout",
                            "kind": 2,
                            "startTimeUnixNano": start_ns,
                            "endTimeUnixNano": end_ns,
                            "attributes": [
                                {"key": "http.request.method", "value": {"stringValue": "GET"}},
                                {"key": "url.path", "value": {"stringValue": "/checkout"}},
                                {"key": "customer.email", "value": {"stringValue": "alice@example.com"}}
                            ]
                        }]
                    }]
                }]
            })
            emit("/v1/logs", {
                "resourceLogs": [{
                    "resource": res,
                    "scopeLogs": [{
                        "scope": {"name": "phoenix-api"},
                        "logRecords": [{
                            "timeUnixNano": end_ns,
                            "severityText": "INFO",
                            "body": {"stringValue": "checkout completed"},
                            "traceId": trace_id,
                            "spanId": span_id,
                            "attributes": [
                                {"key": "customer.email", "value": {"stringValue": "alice@example.com"}}
                            ]
                        }]
                    }]
                }]
            })
            emit("/v1/metrics", {
                "resourceMetrics": [{
                    "resource": res,
                    "scopeMetrics": [{
                        "scope": {"name": "phoenix-api"},
                        "metrics": [{
                            "name": "phoenix.checkout.requests",
                            "sum": {
                                "aggregationTemporality": 2,
                                "isMonotonic": True,
                                "dataPoints": [{
                                    "startTimeUnixNano": start_ns,
                                    "timeUnixNano": end_ns,
                                    "asInt": "1"
                                }]
                            }
                        }]
                    }]
                }]
            })
            body = json.dumps({"status": "ok", "trace_id": trace_id, "span_id": span_id}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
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
      containers:
        - name: api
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
            name: phoenix-api-otel-app
---
apiVersion: v1
kind: Service
metadata:
  name: phoenix-api
  namespace: phoenix
spec:
  selector:
    app: phoenix-api
  ports:
    - port: 8080
      targetPort: 8080
EOF

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/otel-collector --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n observability rollout status deployment/wren-otlp-sink --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-payments --timeout=120s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n phoenix rollout status deployment/phoenix-api --timeout=120s >/dev/null

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with OTel Collector v0.167.0, wren-otlp-sink, phoenix-api, and phoenix-payments"
