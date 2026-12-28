#!/usr/bin/env bash
set -euo pipefail
# shellcheck source=scripts/lib.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/lib.sh"

LAB="${1:-}"
dayzero_require_ready_lab "${LAB}"

WORK_DIR="${DAYZERO_REPO_ROOT}/work/${LAB}"
LAB_DIR="${DAYZERO_REPO_ROOT}/labs/${LAB}"
[ ! -e "${WORK_DIR}" ] || die 2 "work/${LAB} already exists. Refusing to overwrite your work. Move or remove it manually for a fresh copy."
[ -d "${LAB_DIR}/starter" ] || die 1 "error: labs/${LAB}/starter is missing"

dayzero_copy_dir "${LAB_DIR}/starter" "${WORK_DIR}"
[ -f "${LAB_DIR}/NOTES.template.md" ] && cp "${LAB_DIR}/NOTES.template.md" "${WORK_DIR}/NOTES.md"

echo "Workspace ready: work/${LAB}"
echo "Lab brief:       labs/${LAB}/README.md"
echo "Next step:       make up LAB=${LAB}"
