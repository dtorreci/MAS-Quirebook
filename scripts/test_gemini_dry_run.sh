#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
PAYLOAD_FILE="${1:-${SCRIPT_DIR}/sample_payload.json}"
STUDIO_BIN="${STUDIO_BIN:-$(command -v bindu-studio || echo "${HOME}/.local/bin/bindu-studio")}"

KEY="$("${STUDIO_BIN}" secrets get GEMINI_API_KEY --reveal 2>/dev/null | awk '/^Value:/ {print $2}')"
if [[ -z "${KEY}" ]]; then
  echo "Error: GEMINI_API_KEY not found in Bindu vault (set with: bindu-studio secrets set GEMINI_API_KEY --stdin --yes)" >&2
  exit 1
fi

exec "${STUDIO_BIN}" semantic-ai-reactor dry-run \
  --file "${ROOT_DIR}/poc_semantic_reactor_config.gemini.json" \
  --message-types "${ROOT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-session-summarizer \
  --api-key "${KEY}" \
  --payload "${PAYLOAD_FILE}" \
  --json
