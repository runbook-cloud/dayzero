#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 26 (two-clusters-one-network): two single-node kind v1.36.4
# clusters (east + west) with disableDefaultCNI + kubeProxyMode: none, shared
# ephemeral Cilium CA, Cilium v1.20.6 Cluster Mesh over NodePort 32379,
# BGP Control Plane + Egress Gateway enabled, and phoenix workloads in both clusters.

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
CLUSTERMESH_IMAGE="quay.io/cilium/clustermesh-apiserver:v1.20.6@sha256:149c0dd2a31e224b10c6f2edad0182738943d348c818e667378923c9880114ad"

EAST_CLUSTER="${DAYZERO_CLUSTER_PREFIX}-east"
WEST_CLUSTER="${DAYZERO_CLUSTER_PREFIX}-west"
EAST_KUBECONFIG="${DAYZERO_KUBECONFIG}"
WEST_KUBECONFIG="${DAYZERO_STATE_DIR}/west.kubeconfig"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data" "${DAYZERO_STATE_DIR}/ca"
chmod 700 "${DAYZERO_STATE_DIR}"

export HELM_CACHE_HOME="${DAYZERO_STATE_DIR}/helm/cache"
export HELM_CONFIG_HOME="${DAYZERO_STATE_DIR}/helm/config"
export HELM_DATA_HOME="${DAYZERO_STATE_DIR}/helm/data"
export KUBECACHEDIR="${DAYZERO_STATE_DIR}/kube-cache"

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

create_cluster() {
  local name="$1"
  local kc="$2"
  local pod_cidr="$3"
  local svc_cidr="$4"
  local cfg="${DAYZERO_STATE_DIR}/kind-${name}.yaml"

  cat > "${cfg}" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
networking:
  disableDefaultCNI: true
  kubeProxyMode: none
  podSubnet: "${pod_cidr}"
  serviceSubnet: "${svc_cidr}"
nodes:
  - role: control-plane
    image: ${KIND_NODE_IMAGE}
EOF

  if kind_cluster_exists "${name}"; then
    echo "Reusing existing kind cluster ${name}"
    kind export kubeconfig --name "${name}" --kubeconfig "${kc}"
  else
    echo "Creating kind cluster ${name} (${pod_cidr}, ${svc_cidr})"
    kind create cluster \
      --name "${name}" \
      --kubeconfig "${kc}" \
      --config "${cfg}"
  fi
  chmod 600 "${kc}"
}

create_cluster "${EAST_CLUSTER}" "${EAST_KUBECONFIG}" "10.241.0.0/16" "10.96.0.0/16"
create_cluster "${WEST_CLUSTER}" "${WEST_KUBECONFIG}" "10.242.0.0/16" "10.97.0.0/16"

EAST_IP="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "${EAST_CLUSTER}-control-plane")"
WEST_IP="$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "${WEST_CLUSTER}-control-plane")"
if [ -z "${EAST_IP}" ] || [ -z "${WEST_IP}" ]; then
  echo "error: failed to resolve kind control-plane IPs (east=${EAST_IP}, west=${WEST_IP})" >&2
  exit 1
fi

CA_KEY="${DAYZERO_STATE_DIR}/ca/ca.key"
CA_CRT="${DAYZERO_STATE_DIR}/ca/ca.crt"
if [ ! -f "${CA_KEY}" ] || [ ! -f "${CA_CRT}" ]; then
  echo "Generating ephemeral shared Cilium CA in state dir"
  openssl req -x509 -newkey rsa:2048 -nodes \
    -keyout "${CA_KEY}" -out "${CA_CRT}" \
    -days 7 -subj "/CN=Cilium Cluster Mesh CA" >/dev/null 2>&1
  chmod 600 "${CA_KEY}" "${CA_CRT}"
fi
CA_CRT_B64="$(base64 < "${CA_CRT}" | tr -d '\r\n')"
CA_KEY_B64="$(base64 < "${CA_KEY}" | tr -d '\r\n')"

CILIUM_TGZ="${DAYZERO_STATE_DIR}/helm/cilium-${CILIUM_VERSION}.tgz"
if [ ! -f "${CILIUM_TGZ}" ]; then
  KUBECONFIG="${EAST_KUBECONFIG}" helm pull cilium \
    --kubeconfig "${EAST_KUBECONFIG}" \
    --repo "${CILIUM_CHART_REPO}" \
    --version "${CILIUM_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
fi

install_cilium() {
  local cname="$1"
  local cid="$2"
  local kc="$3"
  local local_ip="$4"
  local peer_name="$5"
  local peer_ip="$6"
  local values_file="${DAYZERO_STATE_DIR}/cilium-${cname}.yaml"

  cat > "${values_file}" <<EOF
cluster:
  name: ${cname}
  id: ${cid}
image:
  override: ${CILIUM_IMAGE}
operator:
  replicas: 1
  image:
    override: ${CILIUM_OPERATOR_IMAGE}
ipam:
  mode: kubernetes
kubeProxyReplacement: true
k8sServiceHost: "${local_ip}"
k8sServicePort: 6443
bpf:
  masquerade: true
bgpControlPlane:
  enabled: true
egressGateway:
  enabled: true
hubble:
  enabled: false
tls:
  ca:
    cert: "${CA_CRT_B64}"
    key: "${CA_KEY_B64}"
clustermesh:
  useAPIServer: true
  apiserver:
    image:
      override: ${CLUSTERMESH_IMAGE}
    service:
      type: NodePort
      nodePort: 32379
    kvstoremesh:
      enabled: false
    tls:
      auto:
        method: helm
  config:
    enabled: true
    clusters:
      ${peer_name}:
        address: ${peer_name}.mesh.cilium.io
        port: 32379
        ips:
          - ${peer_ip}
EOF
  chmod 600 "${values_file}"

  echo "Installing Cilium v${CILIUM_VERSION} with Cluster Mesh on ${cname} (${local_ip} <-> ${peer_name}:${peer_ip})"
  KUBECONFIG="${kc}" helm upgrade --install cilium "${CILIUM_TGZ}" \
    --kubeconfig "${kc}" \
    --namespace kube-system \
    -f "${values_file}" >/dev/null
}

install_cilium "east" 1 "${EAST_KUBECONFIG}" "${EAST_IP}" "west" "${WEST_IP}"
install_cilium "west" 2 "${WEST_KUBECONFIG}" "${WEST_IP}" "east" "${EAST_IP}"

for kc in "${EAST_KUBECONFIG}" "${WEST_KUBECONFIG}"; do
  kubectl --kubeconfig "${kc}" -n kube-system rollout status daemonset/cilium --timeout=240s >/dev/null
  kubectl --kubeconfig "${kc}" -n kube-system rollout status deployment/cilium-operator --timeout=180s >/dev/null
  kubectl --kubeconfig "${kc}" -n kube-system rollout status deployment/clustermesh-apiserver --timeout=180s >/dev/null
  kubectl --kubeconfig "${kc}" -n kube-system rollout status deployment/coredns --timeout=120s >/dev/null
done

deploy_workloads() {
  local cname="$1"
  local kc="$2"
  kubectl --kubeconfig "${kc}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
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
      terminationGracePeriodSeconds: 2
      containers:
        - name: payments
          image: ${PYTHON_IMAGE}
          command:
            - python3
            - -c
            - |
              from http.server import BaseHTTPRequestHandler, HTTPServer
              BODY = b'{"cluster":"${cname}","service":"phoenix-payments"}'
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
EOF
  kubectl --kubeconfig "${kc}" -n phoenix rollout status deployment/phoenix-payments --timeout=120s >/dev/null
  kubectl --kubeconfig "${kc}" -n phoenix rollout status deployment/phoenix-caller --timeout=120s >/dev/null
}

echo "Deploying phoenix workloads to east and west"
deploy_workloads "east" "${EAST_KUBECONFIG}"
deploy_workloads "west" "${WEST_KUBECONFIG}"

echo "Waiting for Cilium Cluster Mesh connectivity between east and west"
for _ in $(seq 1 60); do
  east_status="$(kubectl --kubeconfig "${EAST_KUBECONFIG}" -n kube-system exec ds/cilium -- cilium-dbg status --all-clusters 2>/dev/null || true)"
  west_status="$(kubectl --kubeconfig "${WEST_KUBECONFIG}" -n kube-system exec ds/cilium -- cilium-dbg status --all-clusters 2>/dev/null || true)"
  case "${east_status}" in
    *"west: ready"*)
      case "${west_status}" in
        *"east: ready"*)
          echo "Cluster Mesh ready: ${EAST_CLUSTER} <-> ${WEST_CLUSTER}"
          exit 0
          ;;
      esac
      ;;
  esac
  sleep 2
done

echo "error: timed out waiting for Cilium Cluster Mesh readiness" >&2
kubectl --kubeconfig "${EAST_KUBECONFIG}" -n kube-system exec ds/cilium -- cilium-dbg status --all-clusters >&2 || true
kubectl --kubeconfig "${WEST_KUBECONFIG}" -n kube-system exec ds/cilium -- cilium-dbg status --all-clusters >&2 || true
exit 1
