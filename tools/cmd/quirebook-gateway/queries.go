package main

import (
	"fmt"
	"strings"
	"time"
)

// OwnerDashboardPayload is the strictly owner-scoped response rendered by the private portal.
type OwnerDashboardPayload struct {
	Owner         OwnerMeta        `json:"owner"`
	GeneratedAt   string           `json:"generated_at"`
	KPIs          DashboardKPIs    `json:"kpis"`
	Sessions      []map[string]any `json:"sessions"`
	FinOps        []map[string]any `json:"finops"`
	ContextAudits []map[string]any `json:"context_audits"`
	Conflicts     []map[string]any `json:"conflicts"`
	Handoffs      []map[string]any `json:"handoffs"`
	FormatAlerts  []map[string]any `json:"format_alerts"`
}

type OwnerMeta struct {
	OwnerID     string `json:"owner_id"`
	DisplayName string `json:"display_name"`
	BinduGroup  string `json:"bindu_group"`
}

type DashboardKPIs struct {
	TotalSessions       int     `json:"total_sessions"`
	LiveSessions        int     `json:"live_sessions"`
	HandoffsRecommended int     `json:"handoffs_recommended"`
	TotalCostUSD        float64 `json:"total_cost_usd"`
	PotentialSavingsUSD float64 `json:"potential_savings_usd"`
	HeavyContextRepos   int     `json:"heavy_context_repos"`
	ActiveConflicts     int     `json:"active_conflicts"`
	FormatDriftAlerts   int     `json:"format_drift_alerts"`
}

// sqlInClause builds a SQL IN ('a','b') list strictly from pre-validated safeGroupRe identifiers.
func sqlInClause(ids []string) (string, error) {
	if len(ids) == 0 {
		return "", fmt.Errorf("empty identifier list")
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		if !safeGroupRe.MatchString(id) {
			return "", fmt.Errorf("unsafe identifier %q rejected", id)
		}
		parts = append(parts, "'"+id+"'")
	}
	return "(" + strings.Join(parts, ", ") + ")", nil
}

// BuildOwnerSessionsSQL returns a read-only SQL query strictly scoped to owner's AgentSessionTwin rows.
// Uses ZERO printf() or REPLACE() calls to stay 100% compatible with Bindu's read-only SQL sanitizer.
func BuildOwnerSessionsSQL(owner *OwnerConfig) (string, error) {
	inAuthors, err := sqlInClause(owner.AllowedAuthorIDs())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`WITH latest AS (
  SELECT
    "$when" AS updated_at,
    json_extract(raw_json, '$.fields.session_id') AS session_id,
    json_extract(raw_json, '$.fields.provider') AS provider,
    json_extract(raw_json, '$.fields.project_name') AS project_name,
    json_extract(raw_json, '$.fields.machine_id') AS machine_id,
    json_extract(raw_json, '$.fields.title') AS title,
    json_extract(raw_json, '$.fields.status') AS status,
    COALESCE(CAST(json_extract(raw_json, '$.fields.is_live') AS INTEGER), 0) AS is_live,
    COALESCE(CAST(json_extract(raw_json, '$.fields.n_prompts') AS INTEGER), 0) AS n_prompts,
    COALESCE(CAST(json_extract(raw_json, '$.fields.context_tokens') AS INTEGER), 0) AS context_tokens,
    ROUND(COALESCE(CAST(json_extract(raw_json, '$.fields.cache_hit_ratio') AS REAL), 0.0) * 100.0, 1) AS cache_pct,
    ROUND(COALESCE(CAST(json_extract(raw_json, '$.fields.cost_usd') AS REAL), 0.0), 4) AS cost_usd,
    ROUND(COALESCE(CAST(json_extract(raw_json, '$.fields.estimated_handoff_savings_usd') AS REAL), 0.0), 4) AS est_savings_usd,
    COALESCE(CAST(json_extract(raw_json, '$.fields.reread_breakeven_tokens') AS INTEGER), 0) AS reread_breakeven_tokens,
    COALESCE(CAST(json_extract(raw_json, '$.fields.handoff_recommended') AS INTEGER), 0) AS handoff_rec,
    json_extract(raw_json, '$.fields.effective_share_policy') AS share_policy,
    ROW_NUMBER() OVER (PARTITION BY json_extract(raw_json, '$.fields.session_id') ORDER BY datetime("$when") DESC) AS rn
  FROM v_messages
  WHERE "$type" = 'AgentSessionTwin'
    AND json_extract(raw_json, '$.fields.author_id') IN %s
)
SELECT updated_at, session_id, provider, project_name, machine_id, title, status, is_live, n_prompts, context_tokens, cache_pct, cost_usd, est_savings_usd, reread_breakeven_tokens, handoff_rec, share_policy
FROM latest
WHERE rn = 1
ORDER BY updated_at DESC
LIMIT 200`, inAuthors), nil
}

// BuildOwnerFinOpsSQL aggregates spend and counterfactual savings per project strictly for this owner.
func BuildOwnerFinOpsSQL(owner *OwnerConfig) (string, error) {
	inAuthors, err := sqlInClause(owner.AllowedAuthorIDs())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`WITH latest AS (
  SELECT
    json_extract(raw_json, '$.fields.session_id') AS session_id,
    json_extract(raw_json, '$.fields.project_name') AS project_name,
    COALESCE(CAST(json_extract(raw_json, '$.fields.cost_usd') AS REAL), 0.0) AS cost_usd,
    COALESCE(CAST(json_extract(raw_json, '$.fields.estimated_handoff_savings_usd') AS REAL), 0.0) AS savings_usd,
    ROW_NUMBER() OVER (PARTITION BY json_extract(raw_json, '$.fields.session_id') ORDER BY datetime("$when") DESC) AS rn
  FROM v_messages
  WHERE "$type" = 'AgentSessionTwin'
    AND json_extract(raw_json, '$.fields.author_id') IN %s
)
SELECT
  project_name,
  COUNT(*) AS session_count,
  ROUND(SUM(cost_usd), 2) AS total_cost_usd,
  ROUND(SUM(CASE WHEN savings_usd > 0 THEN savings_usd ELSE 0 END), 2) AS potential_savings_usd
FROM latest
WHERE rn = 1
GROUP BY project_name
ORDER BY total_cost_usd DESC`, inAuthors), nil
}

// BuildOwnerContextAuditSQL returns fixed-context token tax audits strictly belonging to this owner.
func BuildOwnerContextAuditSQL(owner *OwnerConfig) (string, error) {
	inGroups, err := sqlInClause(owner.AllowedAuditGroups())
	if err != nil {
		return "", err
	}
	if !safeIdentRe.MatchString(owner.OwnerID) {
		return "", fmt.Errorf("unsafe owner_id %q", owner.OwnerID)
	}
	return fmt.Sprintf(`WITH latest AS (
  SELECT
    json_extract(raw_json, '$.fields.project_id') AS project_id,
    json_extract(raw_json, '$.fields.project_name') AS project_name,
    COALESCE(CAST(json_extract(raw_json, '$.fields.fixed_context_bytes') AS INTEGER), 0) AS fixed_bytes,
    COALESCE(CAST(json_extract(raw_json, '$.fields.fixed_context_tokens') AS INTEGER), 0) AS fixed_tokens,
    COALESCE(CAST(json_extract(raw_json, '$.fields.heavy_context_warning') AS INTEGER), 0) AS heavy_warn,
    COALESCE(json_extract(raw_json, '$.fields.files_audited_csv'), '') AS files_audited,
    COALESCE(json_extract(raw_json, '$.fields.team_share_policy'), 'review') AS team_policy,
    ROW_NUMBER() OVER (PARTITION BY json_extract(raw_json, '$.fields.project_id') ORDER BY datetime("$when") DESC) AS rn
  FROM v_messages
  WHERE "$type" = 'ProjectContextAudit'
    AND ("$group" IN %s OR json_extract(raw_json, '$.fields.project_id') LIKE '%s:%%')
)
SELECT project_name, fixed_tokens, fixed_bytes, heavy_warn, team_policy, files_audited
FROM latest
WHERE rn = 1
ORDER BY fixed_tokens DESC`, inGroups, owner.OwnerID), nil
}

// BuildOwnerConflictsSQL returns concurrent file-edit alerts strictly for this owner's namespaced projects.
func BuildOwnerConflictsSQL(owner *OwnerConfig) (string, error) {
	if !safeIdentRe.MatchString(owner.OwnerID) {
		return "", fmt.Errorf("unsafe owner_id %q", owner.OwnerID)
	}
	return fmt.Sprintf(`SELECT
  "$when" AS detected_at,
  json_extract(raw_json, '$.fields.project_name') AS project_name,
  json_extract(raw_json, '$.fields.severity') AS severity,
  json_extract(raw_json, '$.fields.triggering_session_id') AS session_id,
  json_extract(raw_json, '$.fields.conflicting_sessions_csv') AS peer_sessions,
  json_extract(raw_json, '$.fields.overlapping_files_csv') AS overlapping_files,
  json_extract(raw_json, '$.fields.summary') AS summary
FROM v_messages
WHERE "$type" = 'FileConflictAlert'
  AND json_extract(raw_json, '$.fields.project_id') LIKE '%s:%%'
ORDER BY "$when" DESC
LIMIT 50`, owner.OwnerID), nil
}

// BuildOwnerHandoffsSQL returns handoff recommendations strictly for this owner's sessions.
func BuildOwnerHandoffsSQL(owner *OwnerConfig) (string, error) {
	inAuthors, err := sqlInClause(owner.AllowedAuthorIDs())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`WITH owner_sessions AS (
  SELECT
    json_extract(raw_json, '$.fields.session_id') AS session_id,
    json_extract(raw_json, '$.fields.project_name') AS project_name,
    json_extract(raw_json, '$.fields.title') AS title,
    ROW_NUMBER() OVER (PARTITION BY json_extract(raw_json, '$.fields.session_id') ORDER BY datetime("$when") DESC) AS rn
  FROM v_messages
  WHERE "$type" = 'AgentSessionTwin'
    AND json_extract(raw_json, '$.fields.author_id') IN %s
),
latest AS (
  SELECT
    "$when" AS advised_at,
    json_extract(raw_json, '$.fields.session_id') AS session_id,
    json_extract(raw_json, '$.fields.project_id') AS project_id,
    json_extract(raw_json, '$.fields.provider') AS provider,
    COALESCE(CAST(json_extract(raw_json, '$.fields.context_tokens') AS INTEGER), 0) AS context_tokens,
    ROUND(COALESCE(CAST(json_extract(raw_json, '$.fields.cache_hit_ratio') AS REAL), 0.0) * 100.0, 1) AS cache_pct,
    ROUND(COALESCE(CAST(json_extract(raw_json, '$.fields.cost_usd') AS REAL), 0.0), 2) AS cost_usd,
    ROUND(COALESCE(CAST(json_extract(raw_json, '$.fields.estimated_savings_usd') AS REAL), 0.0), 2) AS estimated_savings_usd,
    COALESCE(CAST(json_extract(raw_json, '$.fields.reread_breakeven_tokens') AS INTEGER), 0) AS reread_breakeven_tokens,
    json_extract(raw_json, '$.fields.reason') AS reason,
    ROW_NUMBER() OVER (PARTITION BY json_extract(raw_json, '$.fields.session_id') ORDER BY datetime("$when") DESC) AS rn
  FROM v_messages
  WHERE "$type" = 'HandoffRecommendation'
)
SELECT
  l.advised_at,
  l.session_id,
  COALESCE(o.project_name, l.project_id) AS project_name,
  COALESCE(o.title, l.session_id) AS title,
  l.provider,
  l.context_tokens,
  l.cache_pct,
  l.cost_usd,
  l.estimated_savings_usd,
  l.reread_breakeven_tokens,
  l.reason
FROM latest l
INNER JOIN owner_sessions o ON o.session_id = l.session_id AND o.rn = 1
WHERE l.rn = 1
ORDER BY l.estimated_savings_usd DESC, l.context_tokens DESC
LIMIT 50`, inAuthors), nil
}

// BuildOwnerFormatAlertsSQL returns schema drift alerts strictly for this owner's sessions.
func BuildOwnerFormatAlertsSQL(owner *OwnerConfig) (string, error) {
	if !safeIdentRe.MatchString(owner.OwnerID) {
		return "", fmt.Errorf("unsafe owner_id %q", owner.OwnerID)
	}
	return fmt.Sprintf(`SELECT
  "$when" AS detected_at,
  json_extract(raw_json, '$.fields.provider') AS provider,
  json_extract(raw_json, '$.fields.severity') AS severity,
  json_extract(raw_json, '$.fields.session_id') AS session_id,
  COALESCE(CAST(json_extract(raw_json, '$.fields.fmt_unknown_count') AS INTEGER), 0) AS unknown_records,
  COALESCE(CAST(json_extract(raw_json, '$.fields.fmt_broken_count') AS INTEGER), 0) AS broken_lines,
  COALESCE(json_extract(raw_json, '$.fields.unknown_types_csv'), '') AS unknown_types,
  json_extract(raw_json, '$.fields.summary') AS summary
FROM v_messages
WHERE "$type" = 'FormatDriftAlert'
  AND json_extract(raw_json, '$.fields.session_id') LIKE '%s:%%'
ORDER BY "$when" DESC
LIMIT 50`, owner.OwnerID), nil
}

// FetchOwnerDashboard executes all 6 strictly owner-scoped read-only queries against Bindu.
func FetchOwnerDashboard(backend BinduBackend, owner *OwnerConfig) (*OwnerDashboardPayload, error) {
	qSessions, err := BuildOwnerSessionsSQL(owner)
	if err != nil {
		return nil, err
	}
	qFinOps, err := BuildOwnerFinOpsSQL(owner)
	if err != nil {
		return nil, err
	}
	qContext, err := BuildOwnerContextAuditSQL(owner)
	if err != nil {
		return nil, err
	}
	qConflicts, err := BuildOwnerConflictsSQL(owner)
	if err != nil {
		return nil, err
	}
	qHandoffs, err := BuildOwnerHandoffsSQL(owner)
	if err != nil {
		return nil, err
	}
	qFormat, err := BuildOwnerFormatAlertsSQL(owner)
	if err != nil {
		return nil, err
	}

	sessions, err := backend.QuerySQL(qSessions)
	if err != nil {
		return nil, fmt.Errorf("sessions query: %w", err)
	}
	finops, err := backend.QuerySQL(qFinOps)
	if err != nil {
		return nil, fmt.Errorf("finops query: %w", err)
	}
	audits, err := backend.QuerySQL(qContext)
	if err != nil {
		return nil, fmt.Errorf("context audits query: %w", err)
	}
	conflicts, err := backend.QuerySQL(qConflicts)
	if err != nil {
		return nil, fmt.Errorf("conflicts query: %w", err)
	}
	handoffs, err := backend.QuerySQL(qHandoffs)
	if err != nil {
		return nil, fmt.Errorf("handoffs query: %w", err)
	}
	formatAlerts, err := backend.QuerySQL(qFormat)
	if err != nil {
		return nil, fmt.Errorf("format alerts query: %w", err)
	}

	var kpis DashboardKPIs
	kpis.TotalSessions = len(sessions)
	for _, row := range sessions {
		if asInt(row["is_live"]) > 0 {
			kpis.LiveSessions++
		}
		if asInt(row["handoff_rec"]) > 0 {
			kpis.HandoffsRecommended++
		}
		kpis.TotalCostUSD += asFloat(row["cost_usd"])
		if sv := asFloat(row["est_savings_usd"]); sv > 0 {
			kpis.PotentialSavingsUSD += sv
		}
	}
	for _, a := range audits {
		if asInt(a["heavy_warn"]) > 0 {
			kpis.HeavyContextRepos++
		}
	}
	kpis.ActiveConflicts = len(conflicts)
	kpis.FormatDriftAlerts = len(formatAlerts)

	return &OwnerDashboardPayload{
		Owner: OwnerMeta{
			OwnerID:     owner.OwnerID,
			DisplayName: owner.DisplayName,
			BinduGroup:  owner.BinduGroup(),
		},
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		KPIs:          kpis,
		Sessions:      sessions,
		FinOps:        finops,
		ContextAudits: audits,
		Conflicts:     conflicts,
		Handoffs:      handoffs,
		FormatAlerts:  formatAlerts,
	}, nil
}
