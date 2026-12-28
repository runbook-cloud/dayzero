#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 6 (fleet-rollout): one kind host cluster running 3 open-source
# vcluster control planes (ledger-staging, ledger-us-east, ledger-eu-west)
# reachable on 127.0.0.1 via NodePort extraPortMappings.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
VCLUSTER_CHART_REPO="https://charts.loft.sh"
VCLUSTER_CHART_VERSION="0.38.1"
CLUSTER_NAMES=("ledger-staging" "ledger-us-east" "ledger-eu-west")
VCLUSTERS=3

mkdir -p "${DAYZERO_STATE_DIR}/clusters" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data" "${DAYZERO_STATE_DIR}/kube-cache"
chmod 700 "${DAYZERO_STATE_DIR}"

export HELM_CACHE_HOME="${DAYZERO_STATE_DIR}/helm/cache"
export HELM_CONFIG_HOME="${DAYZERO_STATE_DIR}/helm/config"
export HELM_DATA_HOME="${DAYZERO_STATE_DIR}/helm/data"
export KUBECACHEDIR="${DAYZERO_STATE_DIR}/kube-cache"

HOST_KUBECONFIG="${DAYZERO_STATE_DIR}/host.kubeconfig"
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
        s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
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

CLUSTER_PORTS=()
if [ -f "${PORTS_FILE}" ]; then
  saved_ports=""
  while IFS='=' read -r k v; do
    if [ "${k}" = "ROLLOUT_VCLUSTER_PORTS" ]; then
      saved_ports="${v}"
    fi
  done < "${PORTS_FILE}"
  if [ -n "${saved_ports}" ]; then
    IFS=' ' read -r -a CLUSTER_PORTS <<< "${saved_ports}"
  fi
fi

if [ "${#CLUSTER_PORTS[@]}" -ne "${VCLUSTERS}" ]; then
  if kind_cluster_exists "${DAYZERO_CLUSTER_PREFIX}"; then
    echo "error: kind cluster '${DAYZERO_CLUSTER_PREFIX}' exists but ${PORTS_FILE} is missing; run make down LAB=fleet-rollout first" >&2
    exit 1
  fi
  CLUSTER_PORTS=()
  while IFS= read -r port; do
    if [ -n "${port}" ]; then
      CLUSTER_PORTS+=("${port}")
    fi
  done < <(allocate_free_ports "${VCLUSTERS}")
  printf 'ROLLOUT_VCLUSTER_PORTS=%s\n' "${CLUSTER_PORTS[*]}" > "${PORTS_FILE}"
  chmod 600 "${PORTS_FILE}"
fi

{
  printf 'kind: Cluster\n'
  printf 'apiVersion: kind.x-k8s.io/v1alpha4\n'
  printf 'nodes:\n'
  printf '  - role: control-plane\n'
  printf '    image: %s\n' "${KIND_NODE_IMAGE}"
  printf '    extraPortMappings:\n'
  i=0
  while [ "${i}" -lt "${VCLUSTERS}" ]; do
    node_port=$((30443 + i))
    host_port="${CLUSTER_PORTS[${i}]}"
    printf '      - containerPort: %s\n' "${node_port}"
    printf '        hostPort: %s\n' "${host_port}"
    printf '        listenAddress: "127.0.0.1"\n'
    printf '        protocol: TCP\n'
    i=$((i + 1))
  done
} > "${KIND_CONFIG}"

if kind_cluster_exists "${DAYZERO_CLUSTER_PREFIX}"; then
  echo "Reusing existing kind host cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind export kubeconfig --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${HOST_KUBECONFIG}"
else
  echo "Creating kind host cluster ${DAYZERO_CLUSTER_PREFIX} for ${VCLUSTERS} virtual clusters"
  kind create cluster \
    --name "${DAYZERO_CLUSTER_PREFIX}" \
    --kubeconfig "${HOST_KUBECONFIG}" \
    --config "${KIND_CONFIG}" \
    --wait 120s
fi
chmod 600 "${HOST_KUBECONFIG}"

CHART_TGZ="${DAYZERO_STATE_DIR}/helm/vcluster-${VCLUSTER_CHART_VERSION}.tgz"
if [ ! -f "${CHART_TGZ}" ]; then
  echo "Pulling vcluster chart ${VCLUSTER_CHART_VERSION}"
  KUBECONFIG="${HOST_KUBECONFIG}" helm pull vcluster \
    --kubeconfig "${HOST_KUBECONFIG}" \
    --repo "${VCLUSTER_CHART_REPO}" \
    --version "${VCLUSTER_CHART_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm"
fi

i=0
while [ "${i}" -lt "${VCLUSTERS}" ]; do
  name="${CLUSTER_NAMES[${i}]}"
  host_port="${CLUSTER_PORTS[${i}]}"
  node_port=$((30443 + i))
  ns="vc-${name}"
  values_file="${DAYZERO_STATE_DIR}/values-${name}.yaml"

  sed \
    -e "s/__NODE_PORT__/${node_port}/g" \
    -e "s/__HOST_PORT__/${host_port}/g" \
    -e "s/__CONTEXT__/${name}/g" \
    "${SCRIPT_DIR}/vcluster-values.yaml.tmpl" > "${values_file}"

  echo "Installing virtual cluster ${name} (127.0.0.1:${host_port} -> NodePort ${node_port})"
  KUBECONFIG="${HOST_KUBECONFIG}" helm upgrade --install "${name}" "${CHART_TGZ}" \
    --kubeconfig "${HOST_KUBECONFIG}" \
    --namespace "${ns}" \
    --create-namespace \
    --values "${values_file}" >/dev/null
  i=$((i + 1))
done

wait_for_readyz() {
  local kc="$1"
  local name="$2"
  local attempt=0
  while [ "${attempt}" -lt 30 ]; do
    if kubectl --kubeconfig "${kc}" --request-timeout=5s get --raw /readyz >/dev/null 2>&1; then
      return 0
    fi
    attempt=$((attempt + 1))
    sleep 2
  done
  echo "error: virtual cluster ${name} did not respond on /readyz after 60s" >&2
  return 1
}

CLUSTERS_YAML=""
CONTEXTS_YAML=""
USERS_YAML=""

i=0
while [ "${i}" -lt "${VCLUSTERS}" ]; do
  name="${CLUSTER_NAMES[${i}]}"
  host_port="${CLUSTER_PORTS[${i}]}"
  server="https://127.0.0.1:${host_port}"
  ns="vc-${name}"
  raw_kc="${DAYZERO_STATE_DIR}/clusters/${name}.raw.kubeconfig"
  clean_kc="${DAYZERO_STATE_DIR}/clusters/${name}.kubeconfig"

  echo "Waiting for virtual cluster ${name} to be ready"
  kubectl --kubeconfig "${HOST_KUBECONFIG}" -n "${ns}" rollout status "deployment/${name}" --timeout=180s >/dev/null
  kubectl --kubeconfig "${HOST_KUBECONFIG}" -n "${ns}" wait --for=condition=Ready pod -l "app=vcluster,release=${name}" --timeout=60s >/dev/null

  secret_attempt=0
  while [ "${secret_attempt}" -lt 30 ]; do
    if kubectl --kubeconfig "${HOST_KUBECONFIG}" -n "${ns}" get secret "vc-${name}" >/dev/null 2>&1; then
      break
    fi
    secret_attempt=$((secret_attempt + 1))
    sleep 1
  done

  kubectl --kubeconfig "${HOST_KUBECONFIG}" -n "${ns}" get secret "vc-${name}" \
    -o go-template='{{index .data "config" | base64decode}}' > "${raw_kc}"
  chmod 600 "${raw_kc}"

  ca_data="$(kubectl --kubeconfig "${raw_kc}" config view --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')"
  cert_data="$(kubectl --kubeconfig "${raw_kc}" config view --raw -o jsonpath='{.users[0].user.client-certificate-data}')"
  key_data="$(kubectl --kubeconfig "${raw_kc}" config view --raw -o jsonpath='{.users[0].user.client-key-data}')"
  rm -f "${raw_kc}"

  cat > "${clean_kc}" <<EOF
apiVersion: v1
kind: Config
clusters:
  - name: ${name}
    cluster:
      certificate-authority-data: ${ca_data}
      server: ${server}
contexts:
  - name: ${name}
    context:
      cluster: ${name}
      user: ${name}
current-context: ${name}
users:
  - name: ${name}
    user:
      client-certificate-data: ${cert_data}
      client-key-data: ${key_data}
EOF
  chmod 600 "${clean_kc}"

  wait_for_readyz "${clean_kc}" "${name}"

  CLUSTERS_YAML="${CLUSTERS_YAML}  - name: ${name}
    cluster:
      certificate-authority-data: ${ca_data}
      server: ${server}
"
  CONTEXTS_YAML="${CONTEXTS_YAML}  - name: ${name}
    context:
      cluster: ${name}
      user: ${name}
"
  USERS_YAML="${USERS_YAML}  - name: ${name}
    user:
      client-certificate-data: ${cert_data}
      client-key-data: ${key_data}
"
  i=$((i + 1))
done

MERGED_TMP="${DAYZERO_KUBECONFIG}.tmp"
{
  printf 'apiVersion: v1\n'
  printf 'kind: Config\n'
  printf 'clusters:\n'
  printf '%s' "${CLUSTERS_YAML}"
  printf 'contexts:\n'
  printf '%s' "${CONTEXTS_YAML}"
  printf 'current-context: %s\n' "${CLUSTER_NAMES[0]}"
  printf 'users:\n'
  printf '%s' "${USERS_YAML}"
} > "${MERGED_TMP}"
chmod 600 "${MERGED_TMP}"
mv "${MERGED_TMP}" "${DAYZERO_KUBECONFIG}"

echo "Fleet ready (${VCLUSTERS} virtual clusters: ${CLUSTER_NAMES[*]})"
