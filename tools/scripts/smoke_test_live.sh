#!/usr/bin/env bash
set -euo pipefail

# End-to-end live smoke test for Modelo 2B against a running local bindu-root.
# Uses ONLY official Bindu channels (MQTT TLS 1885 -> bindu/in, HTTPS 8444 -> /api/v1/messages/sql).
#
# Usage:
#   ./tools/scripts/smoke_test_live.sh                      # prompts interactively (masked password)
#   ./tools/scripts/smoke_test_live.sh --auth user:pass
#   BINDU_STUDIO_AUTH="user:pass" ./tools/scripts/smoke_test_live.sh

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TOOLS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_DIR="$(cd "${TOOLS_DIR}/.." && pwd)"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --auth)
      export BINDU_STUDIO_AUTH="${2:-}"
      shift 2
      ;;
    *)
      echo "Unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

if [[ -z "${BINDU_STUDIO_AUTH:-}" && ( -z "${BINDU_AUTH_USER:-}" || -z "${BINDU_AUTH_PASS:-}" ) ]]; then
  if [[ -t 0 ]]; then
    read -r -p "Bindu username [operator]: " _u
    _u="${_u:-operator}"
    read -r -s -p "Bindu password for ${_u}: " _p
    echo ""
    export BINDU_AUTH_USER="${_u}"
    export BINDU_AUTH_PASS="${_p}"
    unset _u _p
  else
    echo "Set BINDU_STUDIO_AUTH='user:pass' (or pass --auth user:pass) first." >&2
    exit 2
  fi
fi

TMP_DIR="$(mktemp -d)"
GW_PID=""
cleanup() {
  if [[ -n "${GW_PID}" ]]; then
    kill "${GW_PID}" 2>/dev/null || true
    wait "${GW_PID}" 2>/dev/null || true
  fi
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

echo "[1/5] Building quirebook-push and quirebook-gateway..."
(cd "${TOOLS_DIR}" && go build -o bin/quirebook-push ./cmd/quirebook-push && go build -o bin/quirebook-gateway ./cmd/quirebook-gateway)

echo "[2/5] Provisioning 2 isolated test owners (guest-demo & other-guest)..."
OWNERS_FILE="${TMP_DIR}/owners.json"
TOKEN_A="$("${SCRIPT_DIR}/add_owner.sh" guest-demo "Guest Demo" "${OWNERS_FILE}" | awk '/^[[:space:]]*qb_guest-demo_/ {print $1; exit}')"
TOKEN_B="$("${SCRIPT_DIR}/add_owner.sh" other-guest "Other Guest" "${OWNERS_FILE}" | awk '/^[[:space:]]*qb_other-guest_/ {print $1; exit}')"

echo "[3/5] Starting quirebook-gateway on 127.0.0.1:8787 (live Bindu MQTT 1885 + SQL 8444)..."
"${TOOLS_DIR}/bin/quirebook-gateway" \
  --listen 127.0.0.1:8787 \
  --owners "${OWNERS_FILE}" \
  --bindu-mqtt 127.0.0.1:1885 \
  --bindu-sql https://127.0.0.1:8444/api/v1/messages/sql \
  --bindu-insecure \
  --secure-cookie=false \
  --public-url http://127.0.0.1:8787 \
  >"${TMP_DIR}/gateway.log" 2>&1 &
GW_PID=$!

for _ in $(seq 1 20); do
  if curl -fsS http://127.0.0.1:8787/healthz >/dev/null 2>&1; then
    break
  fi
  sleep 0.25
done

echo "[4/5] Pushing live sessions (last 24h) as guest-demo via quirebook-push..."
"${TOOLS_DIR}/bin/quirebook-push" \
  --gateway http://127.0.0.1:8787 \
  --token "${TOKEN_A}" \
  --since-hours 24 \
  --projects-dir "${REPO_DIR}/.."

sleep 2

echo "[5/5] Verifying strict cross-owner isolation via GET /api/v1/dashboard..."
RESP_A="$(curl -fsS -H "Authorization: Bearer ${TOKEN_A}" http://127.0.0.1:8787/api/v1/dashboard)"
RESP_B="$(curl -fsS -H "Authorization: Bearer ${TOKEN_B}" http://127.0.0.1:8787/api/v1/dashboard)"

python3 - "${RESP_A}" "${RESP_B}" <<'PY'
import json, sys
a = json.loads(sys.argv[1])
b = json.loads(sys.argv[2])
sa, aa = len(a.get("sessions") or []), len(a.get("context_audits") or [])
sb, ab = len(b.get("sessions") or []), len(b.get("context_audits") or [])
print(f"  guest-demo  sees: {sa} session(s), {aa} context audit(s), total_cost=${a['kpis']['total_cost_usd']:.2f}")
print(f"  other-guest sees: {sb} session(s), {ab} context audit(s), total_cost=${b['kpis']['total_cost_usd']:.2f}")
if sa == 0 and aa == 0:
    raise SystemExit("FAIL: guest-demo received 0 sessions and 0 audits after live push")
if sb != 0 or ab != 0:
    raise SystemExit(f"FAIL: isolation breach! other-guest saw {sb} sessions / {ab} audits")
print("  PASS: Live Bindu MQTT -> CEL -> SQL -> Owner-Isolated Portal verified with ZERO cross-owner leakage!")
PY
