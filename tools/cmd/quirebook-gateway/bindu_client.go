package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/dtorreci/MAS-Quirebook/tools/pkg/bindumqtt"
	"github.com/dtorreci/MAS-Quirebook/tools/pkg/scanner"
)

// BinduBackend abstracts Bindu's official MQTT ingress (bindu/in) and read-only SQL API (/api/v1/messages/sql).
type BinduBackend interface {
	PublishBatch(envelopes []map[string]any) (int, error)
	QuerySQL(sql string) ([]map[string]any, error)
}

// LiveBinduBackend talks strictly to Bindu's official external integration channels:
//   - Publish: mqtt_integration TLS (bindu/in)
//   - Query:   POST /api/v1/messages/sql (read-only)
type LiveBinduBackend struct {
	MQTTAddr   string
	SQLURL     string
	Username   string
	Password   string
	CAFile     string
	Insecure   bool
	HTTPClient *http.Client
}

// NewLiveBinduBackend builds a configured Bindu integration client.
func NewLiveBinduBackend(mqttAddr, sqlURL, username, password, caFile string, insecure bool) (*LiveBinduBackend, error) {
	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: insecure, //nolint:gosec // explicit opt-in for local loopback dev
	}
	if caFile != "" {
		pemBytes, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read Bindu CA file %s: %w", caFile, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("invalid PEM in Bindu CA file %s", caFile)
		}
		tlsCfg.RootCAs = pool
		tlsCfg.InsecureSkipVerify = false
	}
	return &LiveBinduBackend{
		MQTTAddr: mqttAddr,
		SQLURL:   strings.TrimRight(sqlURL, "/"),
		Username: username,
		Password: password,
		CAFile:   caFile,
		Insecure: insecure,
		HTTPClient: &http.Client{
			Timeout: 20 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: tlsCfg,
			},
		},
	}, nil
}

// PublishBatch connects over TLS to Bindu's mqtt_integration port and publishes
// every SEPN envelope to topic "bindu/in" with QoS 1.
func (b *LiveBinduBackend) PublishBatch(envelopes []map[string]any) (int, error) {
	if len(envelopes) == 0 {
		return 0, nil
	}
	cli, err := bindumqtt.Dial(bindumqtt.Config{
		Addr:     b.MQTTAddr,
		Username: b.Username,
		Password: b.Password,
		CAFile:   b.CAFile,
		Insecure: b.Insecure,
		Timeout:  15 * time.Second,
	})
	if err != nil {
		return 0, err
	}
	defer cli.Close()

	published := 0
	for _, env := range envelopes {
		raw, err := json.Marshal(env)
		if err != nil {
			return published, fmt.Errorf("marshal envelope: %w", err)
		}
		if err := cli.PublishQoS1("bindu/in", raw); err != nil {
			return published, fmt.Errorf("publish envelope #%d (%v): %w", published+1, env["$type"], err)
		}
		published++
	}
	return published, nil
}

// QuerySQL executes a strictly read-only SQL query via Bindu's official POST /api/v1/messages/sql endpoint.
func (b *LiveBinduBackend) QuerySQL(sqlQuery string) ([]map[string]any, error) {
	bodyBytes, err := json.Marshal(map[string]string{"sql": sqlQuery})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, b.SQLURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if b.Username != "" {
		req.SetBasicAuth(b.Username, b.Password)
	}

	resp, err := b.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("query Bindu SQL API: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Bindu SQL API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Status  string `json:"status"`
		Error   string `json:"error"`
		Message string `json:"message"`
		Details struct {
			Columns []string `json:"columns"`
			Rows    []any    `json:"rows"`
		} `json:"details"`
		Columns []string `json:"columns"`
		Rows    []any    `json:"rows"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode Bindu SQL response: %w", err)
	}
	if parsed.Error != "" {
		return nil, fmt.Errorf("Bindu SQL error: %s", parsed.Error)
	}

	cols := parsed.Details.Columns
	rows := parsed.Details.Rows
	if len(rows) == 0 && len(parsed.Rows) > 0 {
		cols = parsed.Columns
		rows = parsed.Rows
	}

	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		switch tv := r.(type) {
		case map[string]any:
			out = append(out, tv)
		case []any:
			m := make(map[string]any, len(cols))
			for i, col := range cols {
				if i < len(tv) {
					m[col] = tv[i]
				}
			}
			out = append(out, m)
		}
	}
	return out, nil
}

// StampAndBuildEnvelopes converts an untrusted client IngestBatch into strictly
// owner-stamped Bindu SEPN envelopes. Client-supplied author_id, author_name,
// $group, $user, and namespace prefixes are NEVER trusted — the gateway forcibly
// overwrites them from the cryptographically verified OwnerConfig.
func StampAndBuildEnvelopes(owner *OwnerConfig, binduUser string, batch *scanner.IngestBatch) ([]map[string]any, int, int, error) {
	if owner == nil {
		return nil, 0, 0, fmt.Errorf("owner is nil")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	group := owner.BinduGroup()
	machineID := scanner.SanitizeSlug(batch.MachineID)

	envelopes := make([]map[string]any, 0, len(batch.Audits)+len(batch.Sessions))
	auditsAccepted := 0
	sessionsAccepted := 0

	// 1. ProjectContextAudit first (so CEL twin materializer sees latest project policy)
	for _, a := range batch.Audits {
		rawProjID := strings.TrimSpace(asString(a["project_id"]))
		if idx := strings.Index(rawProjID, ":"); idx >= 0 {
			rawProjID = rawProjID[idx+1:]
		}
		rawProjID = scanner.SanitizeSlug(rawProjID)
		projName := strings.TrimSpace(asString(a["project_name"]))
		if projName == "" {
			projName = rawProjID
		}
		projName, _ = scanner.ScrubSecrets(projName)
		namespacedProjID := owner.OwnerID + ":" + rawProjID

		teamPolicy := asString(a["team_share_policy"])
		if teamPolicy != "off" && teamPolicy != "review" && teamPolicy != "auto" {
			teamPolicy = "review"
		}
		localOverride := asString(a["local_policy_override"])
		if localOverride != "follow" && localOverride != "review" && localOverride != "off" {
			localOverride = "follow"
		}
		staleDays := asInt(a["stale_days"])
		if staleDays < 1 {
			staleDays = 14
		}
		wipLimit := asInt(a["wip_limit"])
		if wipLimit < 0 {
			wipLimit = 3
		}
		fixedBytes := asInt(a["fixed_context_bytes"])
		if fixedBytes < 0 {
			fixedBytes = 0
		}
		fixedTokens := asInt(a["fixed_context_tokens"])
		if fixedTokens < 0 {
			fixedTokens = 0
		}

		fields := map[string]any{
			"project_id":            namespacedProjID,
			"project_name":          projName,
			"team_share_policy":     teamPolicy,
			"local_policy_override": localOverride,
			"show_costs":            asBool(a["show_costs"]),
			"wip_limit":             wipLimit,
			"fixed_context_bytes":   fixedBytes,
			"fixed_context_tokens":  fixedTokens,
			"heavy_context_warning": asBool(a["heavy_context_warning"]) || fixedTokens > scanner.HeavyContextTokens,
			"files_audited_csv":     strings.TrimSpace(asString(a["files_audited_csv"])),
			"stale_days":            staleDays,
		}

		envelopes = append(envelopes, map[string]any{
			"$type":     "ProjectContextAudit",
			"$group":    group,
			"$producer": namespacedProjID,
			"$user":     binduUser,
			"$when":     now,
			"$where":    map[string]any{"locagram": "/"},
			"fields":    fields,
		})
		auditsAccepted++
	}

	// 2. RawSessionDelta (triggers Bindu CEL reactors: Twin, Conflict, Handoff, Format Drift)
	for _, s := range batch.Sessions {
		rawSID := strings.TrimSpace(asString(s["session_id"]))
		if rawSID == "" {
			continue
		}
		// Strip any pre-existing owner prefix attempt to prevent spoofing
		if idx := strings.Index(rawSID, ":"); idx >= 0 {
			rawSID = rawSID[idx+1:]
		}
		rawSID = scanner.SanitizeSlug(rawSID)
		namespacedSID := owner.OwnerID + ":" + rawSID

		rawProjID := strings.TrimSpace(asString(s["project_id"]))
		if idx := strings.Index(rawProjID, ":"); idx >= 0 {
			rawProjID = rawProjID[idx+1:]
		}
		if idx := strings.Index(rawProjID, "/"); idx >= 0 {
			rawProjID = rawProjID[idx+1:]
		}
		rawProjID = scanner.SanitizeSlug(rawProjID)
		namespacedProjID := owner.OwnerID + ":" + rawProjID

		projName := strings.TrimSpace(asString(s["project_name"]))
		if projName == "" {
			projName = rawProjID
		}
		projName, _ = scanner.ScrubSecrets(projName)

		title := strings.TrimSpace(asString(s["title"]))
		if title == "" {
			title = "(untitled session)"
		}
		title, _ = scanner.ScrubSecrets(title)

		provider := strings.ToLower(strings.TrimSpace(asString(s["provider"])))
		if provider == "" {
			provider = "antigravity"
		}
		lastTS := strings.TrimSpace(asString(s["last_activity_ts"]))
		if lastTS == "" {
			lastTS = now
		}
		sessMachine := scanner.SanitizeSlug(asString(s["machine_id"]))
		if sessMachine == "default" {
			sessMachine = machineID
		}

		statusHint := strings.TrimSpace(asString(s["status_hint"]))
		if statusHint == "" {
			statusHint = "in_progress"
		}
		parentKind := strings.TrimSpace(asString(s["parent_link_kind"]))
		if parentKind == "" {
			parentKind = "none"
		}

		fields := map[string]any{
			"session_id":                    namespacedSID,
			"provider":                      provider,
			"project_id":                    namespacedProjID,
			"project_name":                  projName,
			"machine_id":                    sessMachine,
			"author_id":                     owner.OwnerID,     // FORCIBLY STAMPED
			"author_name":                   owner.DisplayName, // FORCIBLY STAMPED
			"title":                         title,
			"git_branch":                    strings.TrimSpace(asString(s["git_branch"])),
			"status_hint":                   statusHint,
			"is_live":                       asBool(s["is_live"]),
			"n_prompts":                     maxZero(asInt(s["n_prompts"])),
			"n_assistant":                   maxZero(asInt(s["n_assistant"])),
			"n_compactions":                 maxZero(asInt(s["n_compactions"])),
			"tokens_in":                     maxZero(asInt(s["tokens_in"])),
			"tokens_out":                    maxZero(asInt(s["tokens_out"])),
			"tokens_cache_read":             maxZero(asInt(s["tokens_cache_read"])),
			"tokens_cache_write":            maxZero(asInt(s["tokens_cache_write"])),
			"context_tokens":                maxZero(asInt(s["context_tokens"])),
			"cost_usd":                      maxZeroFloat(asFloat(s["cost_usd"])),
			"estimated_handoff_savings_usd": asFloat(s["estimated_handoff_savings_usd"]),
			"reread_breakeven_tokens":       maxZero(asInt(s["reread_breakeven_tokens"])),
			"parent_session_id":             strings.TrimSpace(asString(s["parent_session_id"])),
			"parent_link_kind":              parentKind,
			"files_edited_csv":              strings.TrimSpace(asString(s["files_edited_csv"])),
			"last_activity_ts":              lastTS,
			"fmt_records":                   maxZero(asInt(s["fmt_records"])),
			"fmt_unknown_count":             maxZero(asInt(s["fmt_unknown_count"])),
			"fmt_broken_count":              maxZero(asInt(s["fmt_broken_count"])),
			"fmt_unknown_types_csv":         strings.TrimSpace(asString(s["fmt_unknown_types_csv"])),
			"is_private":                    asBool(s["is_private"]),
		}

		envelopes = append(envelopes, map[string]any{
			"$type":     "RawSessionDelta",
			"$group":    group,
			"$producer": namespacedSID,
			"$user":     binduUser,
			"$when":     now,
			"$where":    map[string]any{"locagram": "/"},
			"fields":    fields,
		})
		sessionsAccepted++
	}

	return envelopes, sessionsAccepted, auditsAccepted, nil
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func asInt(v any) int {
	switch tv := v.(type) {
	case float64:
		return int(tv)
	case int:
		return tv
	case int64:
		return int(tv)
	default:
		return 0
	}
}

func asFloat(v any) float64 {
	switch tv := v.(type) {
	case float64:
		return tv
	case int:
		return float64(tv)
	default:
		return 0
	}
}

func maxZero(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func maxZeroFloat(f float64) float64 {
	if f < 0 {
		return 0
	}
	return f
}
