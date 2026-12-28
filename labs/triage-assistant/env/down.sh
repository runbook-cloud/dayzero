#!/usr/bin/env bash
set -euo pipefail

# Tear down Lab 13 (triage-assistant): clean up generated fixture directory.

if [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

if [ -d "${DAYZERO_STATE_DIR}/fixtures" ]; then
  rm -rf "${DAYZERO_STATE_DIR}/fixtures"
  echo "Removed offline incident fixtures under ${DAYZERO_STATE_DIR}/fixtures"
else
  echo "Fixtures already absent"
fi
