#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 15 (job-runner): create isolated local state directory (pure Go, no containers).

if [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

mkdir -p "${DAYZERO_STATE_DIR}/profiles"
chmod 700 "${DAYZERO_STATE_DIR}"

echo "State directory ready at ${DAYZERO_STATE_DIR}"
