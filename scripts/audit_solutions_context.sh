#!/usr/bin/env bash
# ==============================================================================
# Fixed-Context Token Tax Auditor for Bindu /solutions repositories
# Measures always-loaded agent instruction files (AGENTS.md, CLAUDE.md,
# GEMINI.md, MEMORY.md, .claude/CLAUDE.md) using ~3.5 chars/token.
# Threshold: > 2,500 tokens triggers HEAVY warning (Quirebook FinOps rule).
# ==============================================================================
set -euo pipefail

SOLUTIONS_DIR="${1:-${HOME}/solutions}"
THRESHOLD_TOKENS="${2:-2500}"

printf "%-28s %8s %10s %-10s %s\n" "REPOSITORY" "BYTES" "EST_TOKENS" "STATUS" "FILES"
printf "%-28s %8s %10s %-10s %s\n" "----------------------------" "--------" "----------" "----------" "----------------------------------------"

total_bytes=0
heavy_count=0

for dir in "${SOLUTIONS_DIR}"/*/; do
  [[ -d "${dir}" ]] || continue
  repo="$(basename "${dir}")"
  bytes=0
  files=()
  for name in AGENTS.md CLAUDE.md GEMINI.md MEMORY.md .claude/CLAUDE.md; do
    f="${dir}${name}"
    if [[ -f "${f}" ]]; then
      sz=$(wc -c < "${f}")
      bytes=$((bytes + sz))
      files+=("${name}(${sz}B)")
    fi
  done
  tokens=$(( (bytes * 10) / 35 ))
  total_bytes=$((total_bytes + bytes))
  status="OK"
  if (( tokens > THRESHOLD_TOKENS )); then
    status="HEAVY!"
    heavy_count=$((heavy_count + 1))
  elif (( bytes == 0 )); then
    status="NONE"
  fi
  files_str="none"
  if (( ${#files[@]} > 0 )); then
    files_str="$(IFS=', '; echo "${files[*]}")"
  fi
  printf "%-28s %8d %10d %-10s %s\n" "${repo}" "${bytes}" "${tokens}" "${status}" "${files_str}"
done

total_tokens=$(( (total_bytes * 10) / 35 ))
printf "\nTotal across %s: %d bytes (~%d tokens). Repositories over %d tokens: %d\n" \
  "${SOLUTIONS_DIR}" "${total_bytes}" "${total_tokens}" "${THRESHOLD_TOKENS}" "${heavy_count}"
