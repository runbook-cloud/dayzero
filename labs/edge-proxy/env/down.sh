#!/usr/bin/env bash
set -euo pipefail

# Tear down Lab 16 (edge-proxy): clean up generated log directory.

if [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

if [ -d "${DAYZERO_STATE_DIR}/logs" ]; then
  rm -rf "${DAYZERO_STATE_DIR}/logs"
  echo "Removed logs under ${DAYZERO_STATE_DIR}/logs"
else
  echo "Logs already absent"
fi
