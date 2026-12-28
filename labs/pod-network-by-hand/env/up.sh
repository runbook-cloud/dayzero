#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 4 (pod-network-by-hand): one 2 GiB Ubuntu 26.04 LTS Lima VM
# with Linux networking tools (iproute2, iputils-ping, iptables, util-linux).

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_STATE_DIR and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
mkdir -p "${DAYZERO_STATE_DIR}"
chmod 700 "${DAYZERO_STATE_DIR}"

HOST_OS="$(uname -s)"
if [ "${HOST_OS}" = "Darwin" ]; then
  VM_TYPE="vz"
else
  VM_TYPE="qemu"
fi

VM_NAME="${DAYZERO_CLUSTER_PREFIX}"
LIMA_CFG="${DAYZERO_STATE_DIR}/lima.yaml"
sed -e "s/__VM_TYPE__/${VM_TYPE}/g" "${SCRIPT_DIR}/lima.yaml.tmpl" > "${LIMA_CFG}"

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

if lima_vm_exists "${VM_NAME}"; then
  echo "Reusing existing Lima VM ${VM_NAME}"
  limactl start "${VM_NAME}" >/dev/null
else
  echo "Creating Lima VM ${VM_NAME} (${VM_TYPE}, 2 CPU, 2 GiB RAM)"
  limactl start --name="${VM_NAME}" --tty=false "${LIMA_CFG}" >/dev/null
fi

limactl shell "${VM_NAME}" -- sudo bash -s <<'EOF'
set -euo pipefail
if ! command -v ip >/dev/null 2>&1 || ! command -v ping >/dev/null 2>&1 || ! command -v nsenter >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq
  apt-get install -y -qq iproute2 iputils-ping util-linux iptables >/dev/null
fi
sysctl -w net.ipv4.ip_forward=1 >/dev/null
mkdir -p /var/run/netns /var/lib/wren-cni
EOF

GUEST_UNAME="$(limactl shell "${VM_NAME}" -- uname -m)"
case "${GUEST_UNAME}" in
  aarch64|arm64) GUEST_ARCH="arm64" ;;
  x86_64|amd64)  GUEST_ARCH="amd64" ;;
  *)
    echo "error: unsupported guest architecture '${GUEST_UNAME}'" >&2
    exit 1
    ;;
esac

cat > "${DAYZERO_STATE_DIR}/vm.env" <<EOF
VM_NAME=${VM_NAME}
GUEST_ARCH=${GUEST_ARCH}
EOF
chmod 600 "${DAYZERO_STATE_DIR}/vm.env"

echo "Lima VM ${VM_NAME} ready (guest arch: ${GUEST_ARCH})"
