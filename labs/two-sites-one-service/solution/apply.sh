#!/usr/bin/env bash
set -euo pipefail

# Reference apply script for Lab 11 (two-sites-one-service).
# Copies FRR configs into the Lima VM and restarts per-namespace zebra + bgpd daemons.

if [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

VM_ENV="${DAYZERO_STATE_DIR}/vm.env"
if [ ! -f "${VM_ENV}" ]; then
  echo "error: ${VM_ENV} not found; run make up LAB=two-sites-one-service first" >&2
  exit 1
fi

VM_NAME="$(awk -F= '$1 == "VM_NAME" { print $2 }' "${VM_ENV}")"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

for ns in upstream site-a site-b; do
  cfg="${SCRIPT_DIR}/configs/${ns}.conf"
  if [ ! -f "${cfg}" ]; then
    echo "error: missing ${cfg}" >&2
    exit 1
  fi
  limactl shell "${VM_NAME}" -- sudo tee "/etc/frr/${ns}/frr.conf" >/dev/null < "${cfg}"
done

limactl shell "${VM_NAME}" -- sudo bash -s <<'EOF'
set -euo pipefail

for ns in upstream site-a site-b; do
  pkill -f "/usr/lib/frr/bgpd.*-N ${ns}" >/dev/null 2>&1 || true
  pkill -f "/usr/lib/frr/zebra.*-N ${ns}" >/dev/null 2>&1 || true
  rm -rf "/var/run/frr/${ns}"
  mkdir -p "/var/run/frr/${ns}"
  chown -R frr:frr "/etc/frr/${ns}" "/var/run/frr/${ns}"
done

sleep 0.5

for ns in upstream site-a site-b; do
  ip netns exec "${ns}" /usr/lib/frr/zebra -d -N "${ns}" -f "/etc/frr/${ns}/frr.conf" -i "/var/run/frr/${ns}/zebra.pid" >/dev/null 2>&1 </dev/null
  ip netns exec "${ns}" /usr/lib/frr/bgpd -d -N "${ns}" -f "/etc/frr/${ns}/frr.conf" -i "/var/run/frr/${ns}/bgpd.pid" >/dev/null 2>&1 </dev/null
done
EOF
