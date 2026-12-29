#!/usr/bin/env bash
set -euo pipefail

# Starter apply script for Lab 18 (clusters-as-code).
# Implement OpenTofu init, validate, test, and apply against DAYZERO_KUBECONFIG
# with state stored under DAYZERO_STATE_DIR/tofu/terraform.tfstate.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_STATE_DIR and DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

echo "starter OpenTofu module: not implemented yet"
