#!/usr/bin/env bash
set -euo pipefail

# Tear down Lab 15 (job-runner): clean up generated profile artifacts.

if [ -z "${DAYZERO_STATE_DIR:-}" ]; then
  echo "error: DAYZERO_STATE_DIR must be set" >&2
  exit 2
fi

if [ -d "${DAYZERO_STATE_DIR}/profiles" ]; then
  rm -rf "${DAYZERO_STATE_DIR}/profiles"
  echo "Removed profile artifacts under ${DAYZERO_STATE_DIR}/profiles"
else
  echo "Profile artifacts already absent"
fi
