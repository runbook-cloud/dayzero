#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 11 (two-sites-one-service): one 2 GiB Ubuntu 26.04 LTS Lima VM
# with native FRR and four Linux network namespaces (client, upstream, site-a,
# site-b) wired with point-to-point veth links and per-site anycast HTTP servers.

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

echo "Installing FRR and wiring 4-namespace BGP anycast topology inside ${VM_NAME}"
limactl shell "${VM_NAME}" -- sudo bash -s <<'EOF'
set -euo pipefail

export DEBIAN_FRONTEND=noninteractive
if ! command -v vtysh >/dev/null 2>&1 || ! command -v curl >/dev/null 2>&1 || ! command -v python3 >/dev/null 2>&1; then
  apt-get update -qq
  apt-get install -y -qq frr iproute2 iputils-ping curl python3 >/dev/null
fi

# Stop the default root-namespace FRR service so per-namespace daemons own /var/run/frr/<ns>.
systemctl stop frr >/dev/null 2>&1 || true
systemctl disable frr >/dev/null 2>&1 || true

# Unload restrictive AppArmor profiles that block per-namespace /run/frr/<ns>/ pathspaces.
for prof in /etc/apparmor.d/*bgpd* /etc/apparmor.d/*zebra* /etc/apparmor.d/*frr*; do
  if [ -f "${prof}" ]; then
    apparmor_parser -R "${prof}" >/dev/null 2>&1 || true
  fi
done

# Clean any prior topology state for idempotent re-runs.
pkill -f 'wren_anycast_server.py' >/dev/null 2>&1 || true
for ns in client upstream site-a site-b; do
  pkill -f "/usr/lib/frr/bgpd.*-N ${ns}" >/dev/null 2>&1 || true
  pkill -f "/usr/lib/frr/zebra.*-N ${ns}" >/dev/null 2>&1 || true
  ip netns del "${ns}" >/dev/null 2>&1 || true
done

# Create the four namespaces.
for ns in client upstream site-a site-b; do
  ip netns add "${ns}"
  ip netns exec "${ns}" ip link set lo up
done

# Wire point-to-point veth links:
#   client (10.10.0.2/24)   <---> upstream (10.10.0.1/24)
#   upstream (10.10.1.1/30) <---> site-a (10.10.1.2/30)
#   upstream (10.10.2.1/30) <---> site-b (10.10.2.2/30)
ip link add veth-cli type veth peer name veth-up-cli
ip link set veth-cli netns client
ip link set veth-up-cli netns upstream

ip link add veth-up-a type veth peer name veth-a
ip link set veth-up-a netns upstream
ip link set veth-a netns site-a

ip link add veth-up-b type veth peer name veth-b
ip link set veth-up-b netns upstream
ip link set veth-b netns site-b

# Configure client.
ip netns exec client ip addr add 10.10.0.2/24 dev veth-cli
ip netns exec client ip link set veth-cli up
ip netns exec client ip route add default via 10.10.0.1

# Configure upstream router (enable IPv4 forwarding + L4 ECMP hash policy).
ip netns exec upstream sysctl -w net.ipv4.ip_forward=1 >/dev/null
ip netns exec upstream sysctl -w net.ipv4.fib_multipath_hash_policy=1 >/dev/null
ip netns exec upstream ip addr add 10.10.0.1/24 dev veth-up-cli
ip netns exec upstream ip addr add 10.10.1.1/30 dev veth-up-a
ip netns exec upstream ip addr add 10.10.2.1/30 dev veth-up-b
ip netns exec upstream ip link set veth-up-cli up
ip netns exec upstream ip link set veth-up-a up
ip netns exec upstream ip link set veth-up-b up

# Configure site-a (AS 65101) with anycast VIP 203.0.113.10/32 on loopback.
ip netns exec site-a sysctl -w net.ipv4.ip_forward=1 >/dev/null
ip netns exec site-a ip addr add 10.10.1.2/30 dev veth-a
ip netns exec site-a ip addr add 203.0.113.10/32 dev lo
ip netns exec site-a ip link set veth-a up
ip netns exec site-a ip route add 10.10.0.0/24 via 10.10.1.1

# Configure site-b (AS 65102) with anycast VIP 203.0.113.10/32 on loopback.
ip netns exec site-b sysctl -w net.ipv4.ip_forward=1 >/dev/null
ip netns exec site-b ip addr add 10.10.2.2/30 dev veth-b
ip netns exec site-b ip addr add 203.0.113.10/32 dev lo
ip netns exec site-b ip link set veth-b up
ip netns exec site-b ip route add 10.10.0.0/24 via 10.10.2.1

# Prepare per-namespace FRR config and runtime directories.
for ns in upstream site-a site-b; do
  mkdir -p "/etc/frr/${ns}" "/var/run/frr/${ns}"
  touch "/etc/frr/${ns}/vtysh.conf"
  chown -R frr:frr "/etc/frr/${ns}" "/var/run/frr/${ns}"
done

# Write lightweight HTTP anycast backend responder for phoenix-gateway.
cat > /usr/local/bin/wren_anycast_server.py <<'PYEOF'
#!/usr/bin/env python3
import http.server
import socketserver
import sys

SITE = sys.argv[1]

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = (SITE + "\n").encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, format, *args):
        return

class ReuseTCPServer(socketserver.ThreadingMixIn, socketserver.TCPServer):
    allow_reuse_address = True

with ReuseTCPServer(("203.0.113.10", 8080), Handler) as srv:
    srv.serve_forever()
PYEOF
chmod +x /usr/local/bin/wren_anycast_server.py

nohup ip netns exec site-a python3 /usr/local/bin/wren_anycast_server.py site-a >/var/log/wren-site-a.log 2>&1 </dev/null &
nohup ip netns exec site-b python3 /usr/local/bin/wren_anycast_server.py site-b >/var/log/wren-site-b.log 2>&1 </dev/null &

# Verify both local HTTP servers respond inside their respective namespaces.
for ns in site-a site-b; do
  ok=0
  for _ in $(seq 1 20); do
    if [ "$(ip netns exec "${ns}" curl -fsS --max-time 1 http://203.0.113.10:8080/ 2>/dev/null || true)" = "${ns}" ]; then
      ok=1
      break
    fi
    sleep 0.25
  done
  if [ "${ok}" -ne 1 ]; then
    echo "error: anycast backend in ${ns} did not start" >&2
    exit 1
  fi
done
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

echo "Lima VM ${VM_NAME} ready with 4-namespace FRR anycast topology (guest arch: ${GUEST_ARCH})"
