#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 16 (edge-proxy): create isolated state directory (pure Go, no containers).

if [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

mkdir -p "${DAYZERO_STATE_DIR}/logs"
chmod 700 "${DAYZERO_STATE_DIR}"

echo "State directory ready at ${DAYZERO_STATE_DIR}"
