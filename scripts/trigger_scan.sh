#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
STUDIO_BIN="${STUDIO_BIN:-$(command -v bindu-studio || echo "${HOME}/.local/bin/bindu-studio")}"
AUTH="${1:-${BINDU_STUDIO_AUTH:-}}"

if [[ -z "${AUTH}" ]]; then
  echo "Usage: $0 dtorreci:<password>   (or export BINDU_STUDIO_AUTH=dtorreci:<password>)" >&2
  exit 1
fi

exec "${STUDIO_BIN}" message-samples import \
  --dir "${SCRIPT_DIR}" \
  --file "trigger_scan.json" \
  --auth "${AUTH}"
