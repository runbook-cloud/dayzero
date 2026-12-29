#!/usr/bin/env bash
set -euo pipefail

# Tear down Lab 17 (store-that-survives): remove generated WAL/snapshot data directory.

if [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

if [ -d "${DAYZERO_STATE_DIR}/data" ]; then
  rm -rf "${DAYZERO_STATE_DIR}/data"
  echo "Removed data directory under ${DAYZERO_STATE_DIR}/data"
else
  echo "Data directory already absent"
fi
