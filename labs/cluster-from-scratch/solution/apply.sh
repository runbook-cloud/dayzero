#!/usr/bin/env bash
set -euo pipefail

# Apply Lab 3 reference solution inside the isolated workspace.
if [ -z "${DAYZERO_WORK_DIR:-}" ]; then
  echo "error: DAYZERO_WORK_DIR must be set" >&2
  exit 2
fi

exec "${DAYZERO_WORK_DIR}/bootstrap.sh"
