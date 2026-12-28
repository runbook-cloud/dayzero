#!/usr/bin/env bash
set -euo pipefail

# Tear down ONLY the Lab 3 Lima VMs matching DAYZERO_CLUSTER_PREFIX,
# never reading or modifying ~/.kube/config.

if [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

if ! command -v limactl >/dev/null 2>&1; then
  exit 0
fi

while IFS= read -r vm; do
  case "${vm}" in
    "${DAYZERO_CLUSTER_PREFIX}"|"${DAYZERO_CLUSTER_PREFIX}-"*)
      echo "Deleting Lima VM ${vm}"
      limactl delete --force "${vm}"
      ;;
  esac
done < <(limactl list -q 2>/dev/null || true)
