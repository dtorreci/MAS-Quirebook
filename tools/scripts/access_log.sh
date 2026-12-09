#!/usr/bin/env bash
set -euo pipefail

# Inspect MAS-Quirebook gateway access, auth, dashboard, and ingest activity from systemd journald.
# Usage:
#   ./access_log.sh                       # Summary per owner + last 30 access events (last 7 days)
#   ./access_log.sh --since "24 hours ago"
#   ./access_log.sh --owner alice
#   ./access_log.sh --follow              # Live tail of all gateway access events

SINCE="7 days ago"
OWNER_FILTER=""
FOLLOW=0
LIMIT=30

while [[ $# -gt 0 ]]; do
  case "$1" in
    --since)
      SINCE="${2:?missing value for --since}"
      shift 2
      ;;
    --owner)
      OWNER_FILTER="${2:?missing value for --owner}"
      shift 2
      ;;
    --lines|-n)
      LIMIT="${2:?missing value for --lines}"
      shift 2
      ;;
    --follow|-f)
      FOLLOW=1
      shift
      ;;
    -h|--help)
      sed -n '3,10p' "$0"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

PATTERN='\[(auth|portal|dashboard|ingest)\]'

if [[ "${FOLLOW}" -eq 1 ]]; then
  if [[ -n "${OWNER_FILTER}" ]]; then
    exec journalctl --user -u quirebook-gateway.service -f --no-pager | grep --line-buffered -E "${PATTERN}" | grep --line-buffered "owner=${OWNER_FILTER}\b"
  else
    exec journalctl --user -u quirebook-gateway.service -f --no-pager | grep --line-buffered -E "${PATTERN}"
  fi
fi

LOGS="$(journalctl --user -u quirebook-gateway.service --since "${SINCE}" --no-pager | grep -E "${PATTERN}" || true)"
if [[ -n "${OWNER_FILTER}" ]]; then
  LOGS="$(printf '%s\n' "${LOGS}" | grep -E "owner=${OWNER_FILTER}\b" || true)"
fi

if [[ -z "${LOGS}" ]]; then
  echo "No gateway access events found since '${SINCE}'${OWNER_FILTER:+ for owner '${OWNER_FILTER}'}."
  exit 0
fi

echo "=== Summary by owner (since: ${SINCE}) ==="
printf '%s\n' "${LOGS}" | awk '
{
  ts = $1 " " $2 " " $3
  owner = "-"
  ev = ""
  subev = ""
  for (i = 1; i <= NF; i++) {
    if ($i ~ /^owner=/) {
      owner = substr($i, 7)
    }
    if ($i == "[auth]" || $i == "[portal]" || $i == "[dashboard]" || $i == "[ingest]") {
      ev = $i " " $(i+1)
      subev = $(i+2)
    }
  }
  total[owner]++
  last_ts[owner] = ts
  last_ev[owner] = (ev == "[auth] login" ? ev " " subev : ev)
  if (ev == "[auth] login" && subev == "ok") logins[owner]++
  if ((ev == "[auth] login" && subev == "failed") || ev ~ /unauthorized$/) failed[owner]++
  if (ev == "[dashboard] ok") dash[owner]++
  if (ev == "[ingest] ok" || (ev ~ /^\[ingest\] owner=/)) ingest[owner]++
}
END {
  printf "%-14s %6s %6s %6s %6s %6s  %-16s  %s\n", "OWNER", "EVENTS", "LOGINS", "DASH", "INGEST", "DENIED", "LAST_SEEN", "LAST_EVENT"
  for (o in total) {
    printf "%-14s %6d %6d %6d %6d %6d  %-16s  %s\n", o, total[o], logins[o]+0, dash[o]+0, ingest[o]+0, failed[o]+0, last_ts[o], last_ev[o]
  }
}' | (read -r hdr; echo "$hdr"; sort)

echo ""
echo "=== Recent events (last ${LIMIT}) ==="
printf '%s\n' "${LOGS}" | tail -n "${LIMIT}"
