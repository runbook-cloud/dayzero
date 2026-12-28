#!/usr/bin/env bash
set -euo pipefail

# Tear down Lab 11 (two-sites-one-service): delete the lab-scoped Lima VM.

if [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

VM_NAME="${DAYZERO_CLUSTER_PREFIX}"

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
  echo "Deleting Lima VM ${VM_NAME}"
  limactl delete --force "${VM_NAME}" >/dev/null
else
  echo "Lima VM ${VM_NAME} already absent"
fi
