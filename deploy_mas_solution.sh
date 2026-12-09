#!/usr/bin/env bash
# ==============================================================================
# MAS-Quirebook — Sovereign Coding-Agent Governance & FinOps MAS Pipeline
# Bindu Sovereign AI Fabric v0.52.520 | Zero-Mutation Offline Dry-Run + Merge
# ==============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
STUDIO_BIN="${STUDIO_BIN:-$(command -v bindu-studio || echo "${HOME}/.local/bin/bindu-studio")}"
AUTH="${BINDU_STUDIO_AUTH:-}"
ROOT_URL="${ROOT_URL:-}"
DRY_RUN=false
USE_GEMINI=false

while [[ "$#" -gt 0 ]]; do
  case "$1" in
    --auth) AUTH="$2"; shift 2 ;;
    --root-url) ROOT_URL="$2"; shift 2 ;;
    --dry-run) DRY_RUN=true; shift ;;
    --with-gemini) USE_GEMINI=true; shift ;;
    -y|--yes) shift ;;
    -h|--help)
      cat <<EOF
Usage: $0 [options]

Options:
  --auth <user:pass>    Basic auth credentials for Bindu Root Management API
  --root-url <url>      Bindu Root base URL (optional; defaults to binduConfig.json)
  --dry-run             Execute Step 0 offline Preflight Validation Gate only (zero cluster mutation)
  --with-gemini         Deploy poc_semantic_reactor_config.gemini.json (Google AI Studio secret:GEMINI_API_KEY; checks/creates secret during setup) instead of local Ollama
  -y, --yes             Non-interactive mode
  -h, --help            Show this help message
EOF
      exit 0
      ;;
    *) echo "Unknown flag: $1"; exit 1 ;;
  esac
done

AUTH_FLAGS=()
if [[ -n "${AUTH}" ]]; then AUTH_FLAGS+=("--auth" "${AUTH}"); fi
if [[ -n "${ROOT_URL}" ]]; then AUTH_FLAGS+=("--root-url" "${ROOT_URL}"); fi

echo "================================================================="
echo "MAS-Quirebook — BINDU v0.52.520 VALIDATION & DEPLOYMENT PIPELINE"
echo "================================================================="

# =================================================================
# STEP 0: MANDATORY OFFLINE PREFLIGHT VALIDATION GATE
# =================================================================
echo "[Step 0] Running Offline Preflight Validation Gate..."

echo "  • 0a. Validating Level 0 Message Types (poc_message_types.json — 16 schemas)..."
"${STUDIO_BIN}" message-types validate \
  --config "${SCRIPT_DIR}/poc_message_types.json"

echo "  • 0b. Validating Level 2 CEL Reactors (poc_cel_reactor_config.json — 10 reactors)..."
"${STUDIO_BIN}" cel-reactor validate \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json"

echo "  • 0c. Running in-process CEL dry-runs (Twin, Conflict, Handoff, Format Drift, Knowledge Card, Publisher, Board Proposal, WorkCard WIP, Stale Check)..."
"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-session-twin-materializer \
  --payload '{"session_id":"sess-demo-001","provider":"claude_code","project_id":"mas-quirebook","project_name":"MAS-Quirebook","machine_id":"edge-dev-01","author_id":"p-1234abcd","author_name":"Alice","title":"Implement CEL conflict detector","git_branch":"main","status_hint":"in_progress","is_live":true,"n_prompts":18,"n_assistant":22,"n_compactions":0,"tokens_in":2500,"tokens_out":6400,"tokens_cache_read":165000,"tokens_cache_write":55000,"context_tokens":222500,"cost_usd":1.84,"estimated_handoff_savings_usd":0.62,"reread_breakeven_tokens":45000,"parent_session_id":"","parent_link_kind":"none","files_edited_csv":"poc_cel_reactor_config.json,README.md","last_activity_ts":"2026-12-09T15:30:00Z","fmt_records":95,"fmt_unknown_count":0,"fmt_broken_count":0,"fmt_unknown_types_csv":"","is_private":false}' \
  --db-rows '[{"project_id":"mas-quirebook","team_share_policy":"auto","local_policy_override":"review","show_costs":1,"stale_days":14}]' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-file-conflict-detector \
  --payload '{"session_id":"sess-demo-001","provider":"claude_code","project_id":"mas-quirebook","project_name":"MAS-Quirebook","machine_id":"edge-dev-01","author_id":"p-1234abcd","title":"Implement CEL conflict detector","is_live":true,"n_prompts":5,"n_assistant":6,"tokens_in":1000,"tokens_out":2000,"tokens_cache_read":30000,"tokens_cache_write":5000,"context_tokens":36000,"cost_usd":0.25,"files_edited_csv":"poc_cel_reactor_config.json,README.md","last_activity_ts":"2026-12-09T15:30:00Z","fmt_records":20,"fmt_unknown_count":0,"fmt_broken_count":0}' \
  --db-rows '[{"session_id":"sess-peer-002","project_id":"mas-quirebook","is_live":1,"files_edited_csv":"poc_cel_reactor_config.json,solution.json"}]' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-handoff-advisor \
  --payload '{"session_id":"sess-demo-001","provider":"claude_code","project_id":"mas-quirebook","project_name":"MAS-Quirebook","machine_id":"edge-dev-01","author_id":"p-1234abcd","title":"Implement CEL conflict detector","status":"in_progress","is_live":true,"n_prompts":18,"context_tokens":222500,"cache_hit_ratio":0.7416,"cost_usd":1.84,"estimated_handoff_savings_usd":0.62,"reread_breakeven_tokens":45000,"handoff_recommended":true,"effective_share_policy":"review","show_costs":true,"format_drift_alert":false,"last_activity_ts":"2026-12-09T15:30:00Z","stale_days":14}' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-format-drift-watcher \
  --payload '{"session_id":"sess-drift-009","provider":"claude_code","project_id":"mas-quirebook","project_name":"MAS-Quirebook","machine_id":"edge-dev-01","author_id":"p-1234abcd","title":"Drift sample","is_live":false,"n_prompts":2,"n_assistant":2,"tokens_in":100,"tokens_out":100,"tokens_cache_read":0,"tokens_cache_write":0,"context_tokens":100,"cost_usd":0.01,"last_activity_ts":"2026-12-09T15:30:00Z","fmt_records":10,"fmt_unknown_count":2,"fmt_broken_count":1,"fmt_unknown_types_csv":"future-event-v9"}' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-knowledge-card-gate \
  --payload '{"session_id":"sess-demo-001","project_id":"mas-quirebook","provider":"claude_code","title":"Implement CEL conflict detector","goal":"Detect concurrent edits across sessions","summary":"Added FileConflictAlert schema and CEL gate.","status":"in_progress","outcome":"Validated offline with bindu-studio","next_steps_csv":"Add console conflict radar;Run live smoke test","open_questions_csv":"Keep 24h medium window?","topics_csv":"bindu,cel,finops","files_edited_csv":"poc_cel_reactor_config.json","git_branch":"main","redactions_count":2}' \
  --db-rows '[{"session_id":"sess-demo-001","author_name":"Alice","machine_id":"edge-dev-01","effective_share_policy":"review","show_costs":0,"cost_usd":1.84}]' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-card-publisher \
  --payload '{"decision_id":"dec-001","session_id":"sess-demo-001","project_id":"mas-quirebook","decision_type":"publish_card","outcome":"approved","actor_name":"Alice","notes":"Reviewed card, zero secrets."}' \
  --db-rows '[{"session_id":"sess-demo-001","project_id":"mas-quirebook","provider":"claude_code","author_name":"Alice","machine_id":"edge-dev-01","git_branch":"main","title":"Implement CEL conflict detector","status":"in_progress","goal":"Detect concurrent edits","summary":"Added FileConflictAlert","outcome":"Validated offline","next_steps_csv":"Add radar","open_questions_csv":"","topics_csv":"bindu,cel","files_relative_csv":"poc_cel_reactor_config.json","cost_usd_visible":-1.0}]' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-board-proposal-gate \
  --payload '{"session_id":"sess-demo-001","project_id":"mas-quirebook","provider":"claude_code","title":"Implement CEL conflict detector","goal":"Detect concurrent edits","summary":"Added schema and gate.","status":"in_progress","outcome":"Offline validated.","next_steps_csv":"Wire BPR plugin watcher;Add dashboard","open_questions_csv":"","topics_csv":"bindu,cel","redactions_count":0}' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-workcard-materializer \
  --payload '{"card_id":"card-a1b2c3","project_id":"mas-quirebook","action":"claim","title":"Wire BPR plugin watcher","notes":"From session sess-demo-001","target_column":"doing","actor_id":"p-1234abcd","actor_name":"Alice","assignee_id":"p-1234abcd","assignee_name":"Alice","source_session_id":"sess-demo-001","is_team_card":true}' \
  --db-rows '[{"project_id":"mas-quirebook","wip_limit":3,"assignee_id":"p-1234abcd","doing_count":3}]' \
  --json >/dev/null

"${STUDIO_BIN}" cel-reactor dry-run \
  --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" \
  --message-types "${SCRIPT_DIR}/poc_message_types.json" \
  --reactor-id quirebook-stale-session-notifier \
  --head '{"$producer":"sess-demo-001"}' \
  --payload '{"action":"quirebook_stale_session_check","actual_time":"2026-12-23T15:30:00Z","custom_payload":"{\"session_id\":\"sess-demo-001\"}"}' \
  --db-rows '[{"session_id":"sess-demo-001","project_id":"mas-quirebook","title":"Implement CEL conflict detector","status":"in_progress","context_tokens":222500}]' \
  --json >/dev/null

echo "  • 0d. Validating Level 2 Semantic AI Reactors (local Ollama + Google Gemini AI Studio configs)..."
"${STUDIO_BIN}" semantic-ai-reactor validate \
  --file "${SCRIPT_DIR}/poc_semantic_reactor_config.json" \
  --config "${SCRIPT_DIR}/poc_message_types.json"
"${STUDIO_BIN}" semantic-ai-reactor validate \
  --file "${SCRIPT_DIR}/poc_semantic_reactor_config.gemini.json" \
  --config "${SCRIPT_DIR}/poc_message_types.json"

echo "  • 0e. Validating Level 2 Dashboards (poc_dashboards.json — 7 views)..."
"${STUDIO_BIN}" dashboard validate \
  --file "${SCRIPT_DIR}/poc_dashboards.json"

echo "  • 0f. Running Go unit tests & strict BPR Plugin Doctor (bindu-quirebook-plugin --strict)..."
(cd "${SCRIPT_DIR}/bindu-quirebook-plugin" && go test -v ./...)
"${STUDIO_BIN}" plugin doctor \
  --source "${SCRIPT_DIR}/bindu-quirebook-plugin" \
  --config "${SCRIPT_DIR}/poc_message_types.json" \
  --strict
"${STUDIO_BIN}" plugin certify \
  --source "${SCRIPT_DIR}/bindu-quirebook-plugin" \
  --config "${SCRIPT_DIR}/poc_message_types.json" \
  --dry-run --strict

echo "  • 0g. Validating Level 3 Solution Manifest (solution.json --strict)..."
"${STUDIO_BIN}" solution validate \
  --file "${SCRIPT_DIR}/solution.json" \
  --strict

if [[ "${USE_GEMINI}" == "true" ]]; then
  echo "  • 0h. Checking required Bindu vault secret (GEMINI_API_KEY)..."
  if "${STUDIO_BIN}" secrets list 2>/dev/null | awk '{print $1}' | grep -qx "GEMINI_API_KEY"; then
    echo "    ✅ Secret GEMINI_API_KEY is already configured in Bindu vault."
  else
    if [[ "${DRY_RUN}" == "true" ]]; then
      echo "    ⚠️  Secret GEMINI_API_KEY is NOT configured yet in Bindu vault (dry-run mode: not creating)."
      echo "        On live deploy, this script will prompt securely or read \$GEMINI_API_KEY to create it."
    elif [[ -n "${GEMINI_API_KEY:-}" ]]; then
      echo "    🔐 Creating missing secret GEMINI_API_KEY in Bindu vault from \$GEMINI_API_KEY..."
      printf '%s' "${GEMINI_API_KEY}" | "${STUDIO_BIN}" secrets set GEMINI_API_KEY --stdin --yes
      echo "    ✅ Secret GEMINI_API_KEY created in Bindu vault."
    elif [[ -t 0 ]]; then
      echo "    🔐 Secret GEMINI_API_KEY is missing from Bindu vault."
      echo "       Create one at: https://aistudio.google.com/api-keys"
      read -rsp "       Paste GEMINI_API_KEY (hidden input): " INPUT_GEMINI_KEY
      echo ""
      if [[ -z "${INPUT_GEMINI_KEY}" ]]; then
        echo "Error: GEMINI_API_KEY cannot be empty when deploying with --with-gemini." >&2
        exit 1
      fi
      printf '%s' "${INPUT_GEMINI_KEY}" | "${STUDIO_BIN}" secrets set GEMINI_API_KEY --stdin --yes
      unset INPUT_GEMINI_KEY
      echo "    ✅ Secret GEMINI_API_KEY saved securely to Bindu vault."
    else
      echo "Error: Secret GEMINI_API_KEY is missing in Bindu vault and stdin is non-interactive." >&2
      echo "       Set it first with: printf '%s' '<YOUR_KEY>' | bindu-studio secrets set GEMINI_API_KEY --stdin --yes" >&2
      echo "       Or export GEMINI_API_KEY='<YOUR_KEY>' before running $0 --with-gemini." >&2
      exit 1
    fi
  fi
fi

echo "Step 0 Preflight Validation Gate PASSED (exit code 0)."

if [[ "${DRY_RUN}" == "true" ]]; then
  echo "Dry-run mode completed. Zero changes deployed to Bindu Root."
  exit 0
fi

if [[ -z "${AUTH}" ]]; then
  echo "Credentials required for live deployment: ./deploy_mas_solution.sh --auth <user:pass> --yes"
  exit 1
fi

# =================================================================
# STEP 1-3: NON-DESTRUCTIVE MERGE ROLLOUT
# =================================================================
echo "[Step 1] Merging Level 0 Message Types..."
"${STUDIO_BIN}" message-types merge --in-path "${SCRIPT_DIR}/poc_message_types.json" --all --yes "${AUTH_FLAGS[@]}"

echo "[Step 2] Merging CEL, Semantic AI Reactors, Dashboards & BPR Plugin..."
"${STUDIO_BIN}" cel-reactor merge --file "${SCRIPT_DIR}/poc_cel_reactor_config.json" --yes "${AUTH_FLAGS[@]}"
echo "  • Waiting 5s for bindu-root graceful CEL reload to settle..."
sleep 5

AI_REACTOR_FILE="${SCRIPT_DIR}/poc_semantic_reactor_config.json"
if [[ "${USE_GEMINI}" == "true" ]]; then
  AI_REACTOR_FILE="${SCRIPT_DIR}/poc_semantic_reactor_config.gemini.json"
  echo "  • Using Google AI Studio Gemini config (${AI_REACTOR_FILE})"
fi
"${STUDIO_BIN}" semantic-ai-reactor merge --file "${AI_REACTOR_FILE}" --all --yes "${AUTH_FLAGS[@]}"
echo "  • Waiting 3s for Semantic AI Reactor sync..."
sleep 3
"${STUDIO_BIN}" dashboard merge --file "${SCRIPT_DIR}/poc_dashboards.json" --yes "${AUTH_FLAGS[@]}"
"${STUDIO_BIN}" plugin certify --source "${SCRIPT_DIR}/bindu-quirebook-plugin" --out "${SCRIPT_DIR}/bindu-quirebook-plugin-1.0.0.tar.gz"
"${STUDIO_BIN}" plugin apply --bundle "${SCRIPT_DIR}/bindu-quirebook-plugin-1.0.0.tar.gz" --target root "${AUTH_FLAGS[@]}"

echo "[Step 3] Registering solution manifest & exporting sealed bundle..."
"${STUDIO_BIN}" solution register --file "${SCRIPT_DIR}/solution.json" --yes "${AUTH_FLAGS[@]}"
"${STUDIO_BIN}" solution export --file "${SCRIPT_DIR}/solution.json" --out "${SCRIPT_DIR}/solution.bundle.json" "${AUTH_FLAGS[@]}"
"${STUDIO_BIN}" solution validate --file "${SCRIPT_DIR}/solution.bundle.json" --strict

echo "================================================================="
echo "DEPLOYMENT COMPLETED: quirebook-agent-governance-mas v1.0.0"
echo "================================================================="
