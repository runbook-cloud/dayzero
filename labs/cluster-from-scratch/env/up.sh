#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 3 (cluster-from-scratch): three 2 GiB Ubuntu 26.04 LTS Lima VMs
# connected over rootless user-v2 networking with Kubernetes v1.37.4, etcd v3.5.21,
# CNI plugins v1.6.2, and containerd pre-installed (unconfigured).

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
K8S_VERSION="v1.37.4"
ETCD_VERSION="v3.5.21"
CNI_VERSION="v1.6.2"
PAUSE_IMAGE="registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache"
chmod 700 "${DAYZERO_STATE_DIR}"

HOST_OS="$(uname -s)"
HOST_ARCH="$(uname -m)"
if [ "${HOST_OS}" = "Darwin" ]; then
  VM_TYPE="vz"
else
  VM_TYPE="qemu"
fi
case "${HOST_ARCH}" in
  arm64|aarch64) GUEST_ARCH="arm64" ;;
  x86_64|amd64)  GUEST_ARCH="amd64" ;;
  *)
    echo "error: unsupported host architecture '${HOST_ARCH}'" >&2
    exit 2
    ;;
esac

PORTS_FILE="${DAYZERO_STATE_DIR}/ports.env"
NODES_FILE="${DAYZERO_STATE_DIR}/nodes.env"

allocate_free_port() {
  if [ -d "${DAYZERO_REPO_ROOT}/tools/practice" ]; then
    (cd "${DAYZERO_REPO_ROOT}/tools" && "${GO:-go}" run ./practice freeport 1)
    return 0
  fi
  python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()'
}

API_PORT=""
if [ -f "${PORTS_FILE}" ]; then
  while IFS='=' read -r k v; do
    if [ "${k}" = "API_PORT" ]; then
      API_PORT="${v}"
    fi
  done < "${PORTS_FILE}"
fi
if [ -z "${API_PORT}" ]; then
  API_PORT="$(allocate_free_port)"
  printf 'API_PORT=%s\n' "${API_PORT}" > "${PORTS_FILE}"
  chmod 600 "${PORTS_FILE}"
fi

# Cache Linux binaries once on the host so clean reprovisioning is fast.
BIN_CACHE="${TMPDIR:-/tmp}/dayzero-bin-cache/k8s-${K8S_VERSION}-etcd-${ETCD_VERSION}-cni-${CNI_VERSION}-${GUEST_ARCH}"
mkdir -p "${BIN_CACHE}/cni"

download_if_missing() {
  local url="$1"
  local dest="$2"
  local tmp="${dest}.tmp.$$"
  if [ -f "${dest}" ]; then
    return 0
  fi
  echo "Downloading $(basename "${dest}") (${GUEST_ARCH})"
  curl -fsSL -o "${tmp}" "${url}"
  mv "${tmp}" "${dest}"
}

for bin in kube-apiserver kube-controller-manager kube-scheduler kubelet kube-proxy kubectl; do
  download_if_missing \
    "https://dl.k8s.io/release/${K8S_VERSION}/bin/linux/${GUEST_ARCH}/${bin}" \
    "${BIN_CACHE}/${bin}"
  chmod +x "${BIN_CACHE}/${bin}"
done

if [ ! -f "${BIN_CACHE}/etcd" ] || [ ! -f "${BIN_CACHE}/etcdctl" ]; then
  ETCD_TGZ="${BIN_CACHE}/etcd.tar.gz"
  download_if_missing \
    "https://github.com/etcd-io/etcd/releases/download/${ETCD_VERSION}/etcd-${ETCD_VERSION}-linux-${GUEST_ARCH}.tar.gz" \
    "${ETCD_TGZ}"
  tar -xzf "${ETCD_TGZ}" -C "${BIN_CACHE}" --strip-components=1 \
    "etcd-${ETCD_VERSION}-linux-${GUEST_ARCH}/etcd" \
    "etcd-${ETCD_VERSION}-linux-${GUEST_ARCH}/etcdctl"
  chmod +x "${BIN_CACHE}/etcd" "${BIN_CACHE}/etcdctl"
  rm -f "${ETCD_TGZ}"
fi

if [ ! -f "${BIN_CACHE}/cni/bridge" ]; then
  CNI_TGZ="${BIN_CACHE}/cni-plugins.tgz"
  download_if_missing \
    "https://github.com/containernetworking/plugins/releases/download/${CNI_VERSION}/cni-plugins-linux-${GUEST_ARCH}-${CNI_VERSION}.tgz" \
    "${CNI_TGZ}"
  tar -xzf "${CNI_TGZ}" -C "${BIN_CACHE}/cni"
  rm -f "${CNI_TGZ}"
fi

lima_vm_exists() {
  local target="$1"
  local existing
  while IFS= read -r existing; do
    if [ "${existing}" = "${target}" ]; then
      return 0
    fi
  done < <(limactl list -q 2>/dev/null || true)
  return 1
}

render_lima_yaml() {
  local node="$1"
  local out="$2"
  sed -e "s/__VM_TYPE__/${VM_TYPE}/g" -e "/^__PORT_FORWARDS__$/d" "${SCRIPT_DIR}/lima.yaml.tmpl" > "${out}"
  if [ "${node}" = "cp1" ]; then
    cat >> "${out}" <<EOF
portForwards:
  - guestIP: "0.0.0.0"
    guestPort: 6443
    hostIP: "127.0.0.1"
    hostPort: ${API_PORT}
EOF
  else
    printf 'portForwards: []\n' >> "${out}"
  fi
}

start_vm() {
  local node="$1"
  local vm="${DAYZERO_CLUSTER_PREFIX}-${node}"
  local cfg="${DAYZERO_STATE_DIR}/lima-${node}.yaml"
  render_lima_yaml "${node}" "${cfg}"

  if lima_vm_exists "${vm}"; then
    echo "Reusing existing Lima VM ${vm}"
    limactl start "${vm}" >/dev/null
  else
    echo "Creating Lima VM ${vm} (${VM_TYPE}, 2 CPU, 2 GiB RAM)"
    limactl start --name="${vm}" --tty=false "${cfg}" >/dev/null
  fi
}

# Start cp1 first so Lima caches the Ubuntu cloud image once, then cp2 and cp3 in parallel.
start_vm "cp1"
start_vm "cp2" &
PID_CP2=$!
start_vm "cp3" &
PID_CP3=$!
wait "${PID_CP2}"
wait "${PID_CP3}"

prepare_vm() {
  local node="$1"
  local vm="${DAYZERO_CLUSTER_PREFIX}-${node}"
  echo "Installing base packages and Kubernetes binaries on ${vm}"

  limactl copy \
    "${BIN_CACHE}/kube-apiserver" \
    "${BIN_CACHE}/kube-controller-manager" \
    "${BIN_CACHE}/kube-scheduler" \
    "${BIN_CACHE}/kubelet" \
    "${BIN_CACHE}/kube-proxy" \
    "${BIN_CACHE}/kubectl" \
    "${BIN_CACHE}/etcd" \
    "${BIN_CACHE}/etcdctl" \
    "${vm}:/tmp/" >/dev/null

  COPYFILE_DISABLE=1 tar -czf "${DAYZERO_STATE_DIR}/cni-${node}.tgz" -C "${BIN_CACHE}/cni" .
  limactl copy "${DAYZERO_STATE_DIR}/cni-${node}.tgz" "${vm}:/tmp/cni.tgz" >/dev/null
  rm -f "${DAYZERO_STATE_DIR}/cni-${node}.tgz"

  limactl shell "${vm}" -- sudo bash -s -- "${node}" "${PAUSE_IMAGE}" <<'EOF'
set -euo pipefail
NODE_NAME="$1"
PAUSE_IMG="$2"

hostnamectl set-hostname "${NODE_NAME}"

export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq containerd openssl socat conntrack ipset iptables curl >/dev/null

install -m 0755 \
  /tmp/kube-apiserver \
  /tmp/kube-controller-manager \
  /tmp/kube-scheduler \
  /tmp/kubelet \
  /tmp/kube-proxy \
  /tmp/kubectl \
  /tmp/etcd \
  /tmp/etcdctl \
  /usr/local/bin/
rm -f /tmp/kube-apiserver /tmp/kube-controller-manager /tmp/kube-scheduler /tmp/kubelet /tmp/kube-proxy /tmp/kubectl /tmp/etcd /tmp/etcdctl

mkdir -p /opt/cni/bin /etc/cni/net.d /etc/kubernetes/pki /var/lib/etcd /var/lib/kubelet /var/lib/kube-proxy
tar -xzf /tmp/cni.tgz -C /opt/cni/bin
rm -f /tmp/cni.tgz

cat > /etc/modules-load.d/k8s.conf <<'MODS'
overlay
br_netfilter
MODS
modprobe overlay || true
modprobe br_netfilter || true

cat > /etc/sysctl.d/99-k8s.conf <<'SYSCTL'
net.bridge.bridge-nf-call-iptables = 1
net.bridge.bridge-nf-call-ip6tables = 1
net.ipv4.ip_forward = 1
SYSCTL
sysctl --system >/dev/null

swapoff -a || true

mkdir -p /etc/containerd
containerd config default > /etc/containerd/config.toml
sed -i 's/SystemdCgroup = false/SystemdCgroup = true/g' /etc/containerd/config.toml
sed -i "s|sandbox_image = \".*\"|sandbox_image = \"${PAUSE_IMG}\"|g" /etc/containerd/config.toml
systemctl daemon-reload
systemctl enable --now containerd >/dev/null 2>&1
systemctl restart containerd
EOF
}

prepare_vm "cp1" &
P1=$!
prepare_vm "cp2" &
P2=$!
prepare_vm "cp3" &
P3=$!
wait "${P1}"
wait "${P2}"
wait "${P3}"

get_cluster_net() {
  local vm="$1"
  limactl shell "${vm}" -- bash -c '
    if ip -4 -o addr show dev lima0 >/dev/null 2>&1; then
      ip -4 -o addr show dev lima0 | awk "{print \$2, \$4}" | head -n 1
    else
      ip -4 -o addr show scope global | awk "\$2 != \"lo\" && \$4 !~ /^192\\.168\\.5\\./ {print \$2, \$4}" | head -n 1
    fi
  '
}

CP1_VM="${DAYZERO_CLUSTER_PREFIX}-cp1"
CP2_VM="${DAYZERO_CLUSTER_PREFIX}-cp2"
CP3_VM="${DAYZERO_CLUSTER_PREFIX}-cp3"

CP1_NET="$(get_cluster_net "${CP1_VM}")"
CP2_NET="$(get_cluster_net "${CP2_VM}")"
CP3_NET="$(get_cluster_net "${CP3_VM}")"

CLUSTER_IFACE="${CP1_NET%% *}"
CP1_IP="${CP1_NET#* }"
CP1_IP="${CP1_IP%%/*}"
CP2_IP="${CP2_NET#* }"
CP2_IP="${CP2_IP%%/*}"
CP3_IP="${CP3_NET#* }"
CP3_IP="${CP3_IP%%/*}"

if [ -z "${CLUSTER_IFACE}" ] || [ -z "${CP1_IP}" ] || [ -z "${CP2_IP}" ] || [ -z "${CP3_IP}" ]; then
  echo "error: failed to discover user-v2 IPv4 addresses (iface='${CLUSTER_IFACE}' cp1='${CP1_IP}' cp2='${CP2_IP}' cp3='${CP3_IP}')" >&2
  limactl shell "${CP1_VM}" -- ip -4 -o addr show >&2 || true
  exit 1
fi

for vm in "${CP1_VM}" "${CP2_VM}" "${CP3_VM}"; do
  limactl shell "${vm}" -- sudo bash -s -- "${CP1_IP}" "${CP2_IP}" "${CP3_IP}" <<'EOF'
set -euo pipefail
sed -i '/# dayzero-cp$/d' /etc/hosts
printf '%s cp1 # dayzero-cp\n%s cp2 # dayzero-cp\n%s cp3 # dayzero-cp\n' "$1" "$2" "$3" >> /etc/hosts
EOF
done

cat > "${NODES_FILE}" <<EOF
CP1_VM=${CP1_VM}
CP2_VM=${CP2_VM}
CP3_VM=${CP3_VM}
CP1_IP=${CP1_IP}
CP2_IP=${CP2_IP}
CP3_IP=${CP3_IP}
CLUSTER_IFACE=${CLUSTER_IFACE}
API_PORT=${API_PORT}
EOF
chmod 600 "${NODES_FILE}"

echo "Three Lima VMs ready: cp1=${CP1_IP}, cp2=${CP2_IP}, cp3=${CP3_IP} (host API port 127.0.0.1:${API_PORT})"
