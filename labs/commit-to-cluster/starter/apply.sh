#!/usr/bin/env bash
set -euo pipefail

# Starter pipeline script for Lab 14 (commit-to-cluster).
# Implement build, Trivy SBOM + vulnerability scan, Cosign signing,
# Kyverno verifyImages policy application, and digest-pinned deployment.

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_STATE_DIR and DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

echo "starter pipeline: not implemented yet"
