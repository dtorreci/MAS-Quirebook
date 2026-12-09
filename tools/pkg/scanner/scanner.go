// Package scanner implements the pure-Go, zero-dependency coding-agent log scanner,
// counterfactual handoff FinOps simulator, fixed-context token auditor, and
// deterministic secret scrubber shared by MAS-Quirebook standalone tools.
//
// Privacy invariant: raw session transcripts NEVER leave the local machine.
// Only redacted session metadata deltas (RawSessionDelta) and fixed-context
// file byte/token counts (ProjectContextAudit) are produced.
package scanner

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	CharsPerToken        = 3.5
	HeavyContextTokens   = 2500
	DefaultHandoffAt     = 200000
	DefaultHandoffPrompt = 3000
	summaryPricePerKChar = 0.0003
	maxLineBytes         = 16 * 1024 * 1024 // 16 MiB streaming buffer
)

var (
	typePrefixRe = regexp.MustCompile(`^\{"type":"([a-z-]+)"`)

	skipRecordTypes = map[string]bool{
		"api-request-blob":      true,
		"api-request-shape":     true,
		"api-request":           true,
		"api-request-route":     true,
		"file-history-snapshot": true,
		"data-flow-records":     true,
		"data-flow-incomplete":  true,
		"atis-latch":            true,
		"session-owner":         true,
	}

	knownRecordTypes = map[string]bool{
		"api-request-blob": true, "api-request-shape": true, "api-request": true,
		"api-request-route": true, "file-history-snapshot": true, "data-flow-records": true,
		"data-flow-incomplete": true, "atis-latch": true, "session-owner": true,
		"user": true, "assistant": true, "system": true, "summary": true,
		"custom-title": true, "ai-title": true, "tag": true, "last-prompt": true,
		"cost-state": true, "derived-from": true, "attachment": true,
		"permission-mode": true, "mode": true, "queue-operation": true,
		"file-history-delta": true, "bridge-session": true, "tools-used": true,
		"artifact-autoreact-ledger": true, "progress": true, "agent-name": true,
		"pr-link": true,
	}

	editToolNames = map[string]bool{
		"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true,
	}

	notHumanPrefixes = []string{
		"<command-", "<local-command", "<bash-", "<system-reminder",
		"<task-notification", "<user-memory-input", "Caveat:",
	}

	contextFileNames = []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", "MEMORY.md"}

	workspaceMarkers = []string{
		"/solutions/", "/projects/", "/repos/", "/workspace/", "/workspaces/",
		"/code/", "/dev/", "/src/", "/git/",
	}

	secretRegexes = []*regexp.Regexp{
		regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{30,}`),
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}`),
		regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`),
		regexp.MustCompile(`\bAQ\.[0-9A-Za-z._-]{35,}\b`),
		regexp.MustCompile(`\bqb_[a-z0-9_-]+_[A-Za-z0-9_-]{16,}\b`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
	}

	assignedSecretRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)(\s*[:=]\s*)(["']?)[^\s"',;]{4,}`)
	slugCleanRe      = regexp.MustCompile(`[^a-z0-9\-_]+`)
	convUUIDRe       = regexp.MustCompile(`^[0-9a-fA-F]{8,40}(?:-[0-9a-fA-F]{4,12})*$`)
	userReqTagRe     = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)

	agyKnownRecordTypes = map[string]bool{
		"USER_INPUT": true, "PLANNER_RESPONSE": true, "GENERIC": true,
		"SYSTEM_MESSAGE": true, "CHECKPOINT": true, "ERROR_MESSAGE": true,
		"SYSTEM": true, "TOOL_RESULT": true, "METADATA": true,
	}
	agyEditTools = map[string]bool{
		"write_file": true, "edit_file": true,
	}

	codexKnownRecordTypes = map[string]bool{
		"session_meta": true, "turn_context": true, "response_item": true,
		"event_msg": true, "compacted": true, "state": true,
	}
	codexEditTools = map[string]bool{
		"apply_patch": true, "write_file": true, "edit_file": true,
		"create_file": true, "replace_file": true,
	}
	codexPatchFileRe = regexp.MustCompile(`(?m)^\*\*\* (?:Update|Add|Delete) File:\s*(.+)$`)

	cursorKnownRoles = map[string]bool{
		"user": true, "assistant": true, "system": true, "tool": true,
	}
	cursorKnownTypes = map[string]bool{
		"user": true, "assistant": true, "system": true, "result": true,
		"tool_call": true, "tool_result": true, "thinking": true,
	}
	cursorEditTools = map[string]bool{
		"Write": true, "StrReplace": true, "Edit": true, "MultiEdit": true,
		"Delete": true, "ApplyPatch": true, "EditNotebook": true, "NotebookEdit": true,
		"edit_file": true, "write_file": true, "search_replace": true,
	}
)

// ModelPrice holds USD per 1M tokens for counterfactual handoff pricing.
type ModelPrice struct {
	InputPerM  float64
	OutputPerM float64
	ReadPerM   float64
	WritePerM  float64
}

var modelPrices = map[string]ModelPrice{
	"opus":         {InputPerM: 15.0, OutputPerM: 75.0, ReadPerM: 1.5, WritePerM: 18.75},
	"sonnet":       {InputPerM: 3.0, OutputPerM: 15.0, ReadPerM: 0.3, WritePerM: 3.75},
	"haiku":        {InputPerM: 0.8, OutputPerM: 4.0, ReadPerM: 0.08, WritePerM: 1.0},
	"gemini-flash": {InputPerM: 0.3, OutputPerM: 2.5, ReadPerM: 0.075, WritePerM: 0.375},
	"gemini-pro":   {InputPerM: 1.25, OutputPerM: 10.0, ReadPerM: 0.3125, WritePerM: 1.5625},
	"codex":        {InputPerM: 1.25, OutputPerM: 10.0, ReadPerM: 0.125, WritePerM: 1.25},
	"o-series":     {InputPerM: 2.0, OutputPerM: 8.0, ReadPerM: 0.5, WritePerM: 2.0},
	"default":      {InputPerM: 3.0, OutputPerM: 15.0, ReadPerM: 0.3, WritePerM: 3.75},
}

// TurnUsage captures per-turn token usage for counterfactual handoff simulation.
type TurnUsage struct {
	Model           string
	InputTokens     int
	OutputTokens    int
	CacheReadTokens int
	CacheWrite      int
	ContextTokens   int
	AfterCompaction bool
}

// ParsedSession represents normalized session telemetry + format health.
type ParsedSession struct {
	SessionID             string
	Provider              string
	ProjectID             string
	ProjectName           string
	Cwd                   string
	GitBranch             string
	Title                 string
	NPrompts              int
	NAssistant            int
	NCompactions          int
	TokensIn              int
	TokensOut             int
	TokensCacheRead       int
	TokensCacheWrite      int
	ContextTokens         int
	CostUSD               float64
	EstimatedSavingsUSD   float64
	RereadBreakevenTokens int
	ParentSessionID       string
	ParentLinkKind        string
	FilesEdited           []string
	LastActivityTS        string
	FmtRecords            int
	FmtUnknownCount       int
	FmtBrokenCount        int
	FmtUnknownTypes       []string
	IsLive                bool
	RedactionsCount       int
	Turns                 []TurnUsage
}

// HandoffSimulation holds counterfactual handoff FinOps output.
type HandoffSimulation struct {
	Handoffs              int
	ActualCostUSD         float64
	CounterfactualCostUSD float64
	SavingsUSD            float64
	RereadBreakevenTokens int
}

// ScanOptions configures a local workstation scan.
type ScanOptions struct {
	ClaudeDir        string
	AgyDir           string
	CodexDir         string
	CursorDir        string
	ProjectsDir      string
	MachineID        string
	HandoffThreshold int
	Since            time.Time
	PrivacyStrict    bool
}

// IngestBatch is the sanitized JSON bundle sent from quirebook-push to quirebook-gateway.
// It contains ONLY numeric/structural telemetry and redacted titles — NEVER raw transcripts.
type IngestBatch struct {
	SchemaVersion string           `json:"schema_version"`
	ScannedAt     string           `json:"scanned_at"`
	MachineID     string           `json:"machine_id"`
	Sessions      []map[string]any `json:"sessions"`
	Audits        []map[string]any `json:"audits"`
}

// ScanSummary gives quick stats for CLI output.
type ScanSummary struct {
	TotalSessions    int
	ClaudeSessions   int
	AgySessions      int
	CodexSessions    int
	CursorSessions   int
	ProjectsAudited  int
	TotalCostUSD     float64
	TotalSavingsUSD  float64
	TotalRedactions  int
	FormatDriftCount int
}

// ScanWorkstation scans local Claude Code logs, Agy logs, and optional projects root,
// returning a strictly redacted IngestBatch ready for dry-run inspection or gateway push.
func ScanWorkstation(opts ScanOptions) (*IngestBatch, ScanSummary, error) {
	threshold := opts.HandoffThreshold
	if threshold < 10000 {
		threshold = DefaultHandoffAt
	}
	machineID := strings.TrimSpace(opts.MachineID)
	if machineID == "" {
		if opts.PrivacyStrict {
			machineID = ShortHash("host", DefaultMachineID())
		} else {
			machineID = DefaultMachineID()
		}
	} else {
		machineID = SanitizeSlug(machineID)
	}

	batch := &IngestBatch{
		SchemaVersion: "1.0.0",
		ScannedAt:     time.Now().UTC().Format(time.RFC3339),
		MachineID:     machineID,
		Sessions:      []map[string]any{},
		Audits:        []map[string]any{},
	}
	var summary ScanSummary

	// 1. Optional fixed-context audit across project directories
	if strings.TrimSpace(opts.ProjectsDir) != "" {
		audits, err := AuditProjectsDir(opts.ProjectsDir)
		if err == nil {
			if opts.PrivacyStrict {
				for _, a := range audits {
					anonProj := AnonymizeProjectSlug(strField(a, "project_id"), strField(a, "project_name"))
					a["project_id"] = anonProj
					a["project_name"] = anonProj
				}
			}
			batch.Audits = append(batch.Audits, audits...)
			summary.ProjectsAudited = len(audits)
		}
	}

	// 2. Scan Claude Code JSONL sessions
	if strings.TrimSpace(opts.ClaudeDir) != "" {
		projectsPath := filepath.Join(opts.ClaudeDir, "projects")
		entries, err := os.ReadDir(projectsPath)
		if err == nil {
			liveSessions := readLiveClaudeSessions(filepath.Join(opts.ClaudeDir, "sessions"))
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				projDir := filepath.Join(projectsPath, entry.Name())
				files, err := os.ReadDir(projDir)
				if err != nil {
					continue
				}
				for _, f := range files {
					if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
						continue
					}
					fullPath := filepath.Join(projDir, f.Name())
					if !opts.Since.IsZero() {
						if st, err := os.Stat(fullPath); err == nil && st.ModTime().Before(opts.Since) {
							continue
						}
					}
					sid := strings.TrimSuffix(f.Name(), ".jsonl")
					parsed, err := ParseClaudeSessionFile(fullPath, sid, entry.Name(), threshold)
					if err != nil {
						continue
					}
					if parsed.NPrompts == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
						continue
					}
					parsed.IsLive = liveSessions[parsed.SessionID]
					if opts.PrivacyStrict {
						parsed.ApplyStrictPrivacy()
					}
					batch.Sessions = append(batch.Sessions, parsed.ToDeltaFields(machineID, ""))
					summary.TotalSessions++
					summary.ClaudeSessions++
					summary.TotalCostUSD += parsed.CostUSD
					summary.TotalSavingsUSD += parsed.EstimatedSavingsUSD
					summary.TotalRedactions += parsed.RedactionsCount
					if parsed.FmtUnknownCount > 0 || parsed.FmtBrokenCount > 0 {
						summary.FormatDriftCount++
					}
				}
			}
		}
	}

	// 3. Scan Agy / Antigravity CLI sessions
	if strings.TrimSpace(opts.AgyDir) != "" {
		entries, err := os.ReadDir(opts.AgyDir)
		if err == nil {
			for _, entry := range entries {
				if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
					continue
				}
				tPath := filepath.Join(opts.AgyDir, entry.Name(), ".system_generated", "logs", "transcript.jsonl")
				st, err := os.Stat(tPath)
				if err != nil || st.IsDir() {
					continue
				}
				if !opts.Since.IsZero() && st.ModTime().Before(opts.Since) {
					continue
				}
				parsed, err := ParseAgySessionFile(tPath, entry.Name(), threshold)
				if err != nil {
					continue
				}
				if parsed.NPrompts == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
					continue
				}
				parsed.IsLive = time.Since(st.ModTime()) < 5*time.Minute
				if opts.PrivacyStrict {
					parsed.ApplyStrictPrivacy()
				}
				batch.Sessions = append(batch.Sessions, parsed.ToDeltaFields(machineID, ""))
				summary.TotalSessions++
				summary.AgySessions++
				summary.TotalCostUSD += parsed.CostUSD
				summary.TotalSavingsUSD += parsed.EstimatedSavingsUSD
				summary.TotalRedactions += parsed.RedactionsCount
				if parsed.FmtUnknownCount > 0 || parsed.FmtBrokenCount > 0 {
					summary.FormatDriftCount++
				}
			}
		}
	}

	// 4. Scan OpenAI Codex CLI sessions ($CODEX_HOME/sessions/**/rollout-*.jsonl and archived_sessions/)
	if strings.TrimSpace(opts.CodexDir) != "" {
		for _, sub := range []string{"sessions", "archived_sessions"} {
			walkRoot := filepath.Join(opts.CodexDir, sub)
			_ = filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
					return nil
				}
				st, statErr := d.Info()
				if statErr != nil {
					return nil
				}
				if !opts.Since.IsZero() && st.ModTime().Before(opts.Since) {
					return nil
				}
				fallbackSID := strings.TrimSuffix(d.Name(), ".jsonl")
				parsed, parseErr := ParseCodexSessionFile(path, fallbackSID, threshold)
				if parseErr != nil {
					return nil
				}
				if parsed.NPrompts == 0 && parsed.NAssistant == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
					return nil
				}
				parsed.IsLive = sub == "sessions" && time.Since(st.ModTime()) < 5*time.Minute
				if opts.PrivacyStrict {
					parsed.ApplyStrictPrivacy()
				}
				batch.Sessions = append(batch.Sessions, parsed.ToDeltaFields(machineID, ""))
				summary.TotalSessions++
				summary.CodexSessions++
				summary.TotalCostUSD += parsed.CostUSD
				summary.TotalSavingsUSD += parsed.EstimatedSavingsUSD
				summary.TotalRedactions += parsed.RedactionsCount
				if parsed.FmtUnknownCount > 0 || parsed.FmtBrokenCount > 0 {
					summary.FormatDriftCount++
				}
				return nil
			})
		}
	}

	// 5. Scan Cursor agent transcripts (~/.cursor/projects/<slug>/agent-transcripts/<id>/<id>.jsonl)
	if strings.TrimSpace(opts.CursorDir) != "" {
		cursorProjects := filepath.Join(opts.CursorDir, "projects")
		entries, err := os.ReadDir(cursorProjects)
		if err == nil {
			for _, entry := range entries {
				if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
					continue
				}
				projSlug := entry.Name()
				transcriptsRoot := filepath.Join(cursorProjects, projSlug, "agent-transcripts")
				_ = filepath.WalkDir(transcriptsRoot, func(path string, d os.DirEntry, walkErr error) error {
					if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
						return nil
					}
					st, statErr := d.Info()
					if statErr != nil {
						return nil
					}
					if !opts.Since.IsZero() && st.ModTime().Before(opts.Since) {
						return nil
					}
					sid := strings.TrimSuffix(d.Name(), ".jsonl")
					parsed, parseErr := ParseCursorSessionFile(path, sid, projSlug, st.ModTime(), threshold)
					if parseErr != nil {
						return nil
					}
					if parsed.NPrompts == 0 && parsed.NAssistant == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
						return nil
					}
					parsed.IsLive = time.Since(st.ModTime()) < 5*time.Minute
					if opts.PrivacyStrict {
						parsed.ApplyStrictPrivacy()
					}
					batch.Sessions = append(batch.Sessions, parsed.ToDeltaFields(machineID, ""))
					summary.TotalSessions++
					summary.CursorSessions++
					summary.TotalCostUSD += parsed.CostUSD
					summary.TotalSavingsUSD += parsed.EstimatedSavingsUSD
					summary.TotalRedactions += parsed.RedactionsCount
					if parsed.FmtUnknownCount > 0 || parsed.FmtBrokenCount > 0 {
						summary.FormatDriftCount++
					}
					return nil
				})
			}
		}
	}

	summary.TotalCostUSD = round4(summary.TotalCostUSD)
	summary.TotalSavingsUSD = round4(summary.TotalSavingsUSD)
	return batch, summary, nil
}

// ToDeltaFields renders a ParsedSession into the exact RawSessionDelta@1.0.0 fields map.
func (ps *ParsedSession) ToDeltaFields(machineID, authorID string) map[string]any {
	return map[string]any{
		"session_id":                    ps.SessionID,
		"provider":                      ps.Provider,
		"project_id":                    ps.ProjectID,
		"project_name":                  ps.ProjectName,
		"machine_id":                    machineID,
		"author_id":                     authorID,
		"author_name":                   authorID,
		"title":                         ps.Title,
		"git_branch":                    ps.GitBranch,
		"status_hint":                   "in_progress",
		"is_live":                       ps.IsLive,
		"n_prompts":                     ps.NPrompts,
		"n_assistant":                   ps.NAssistant,
		"n_compactions":                 ps.NCompactions,
		"tokens_in":                     ps.TokensIn,
		"tokens_out":                    ps.TokensOut,
		"tokens_cache_read":             ps.TokensCacheRead,
		"tokens_cache_write":            ps.TokensCacheWrite,
		"context_tokens":                ps.ContextTokens,
		"cost_usd":                      round4(ps.CostUSD),
		"estimated_handoff_savings_usd": round4(ps.EstimatedSavingsUSD),
		"reread_breakeven_tokens":       ps.RereadBreakevenTokens,
		"parent_session_id":             ps.ParentSessionID,
		"parent_link_kind":              ps.ParentLinkKind,
		"files_edited_csv":              strings.Join(ps.FilesEdited, ","),
		"last_activity_ts":              ps.LastActivityTS,
		"fmt_records":                   ps.FmtRecords,
		"fmt_unknown_count":             ps.FmtUnknownCount,
		"fmt_broken_count":              ps.FmtBrokenCount,
		"fmt_unknown_types_csv":         strings.Join(ps.FmtUnknownTypes, ","),
		"is_private":                    false,
	}
}

// ParseAgySessionFile parses an Antigravity CLI (Agy) transcript.jsonl file.
func ParseAgySessionFile(path, sessionID string, handoffAt int) (*ParsedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseAgySessionReader(f, sessionID, handoffAt)
}

// ParseAgySessionReader parses an Antigravity CLI (Agy) transcript stream.
func ParseAgySessionReader(r io.Reader, sessionID string, handoffAt int) (*ParsedSession, error) {
	ps := &ParsedSession{
		SessionID:      sessionID,
		Provider:       "antigravity",
		ProjectID:      "antigravity-workspace",
		ProjectName:    "antigravity-workspace",
		ParentLinkKind: "none",
	}

	var (
		firstPrompt string
		compacted   bool
		unknownSet  = map[string]bool{}
		editedSet   = map[string]bool{}
		projectHits = map[string]int{}
	)

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), maxLineBytes)

	for sc.Scan() {
		trimmed := strings.TrimSpace(sc.Text())
		if trimmed == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(trimmed), &rec); err != nil {
			ps.FmtBrokenCount++
			continue
		}
		ps.FmtRecords++

		recType := strField(rec, "type")
		if recType != "" && !agyKnownRecordTypes[recType] {
			ps.FmtUnknownCount++
			unknownSet[recType] = true
		}
		if ts := strField(rec, "created_at"); ts != "" {
			ps.LastActivityTS = ts
		}

		switch recType {
		case "CHECKPOINT":
			ps.NCompactions++
			compacted = true
		case "USER_INPUT":
			prompt := extractAgyUserRequest(strField(rec, "content"))
			if prompt != "" {
				ps.NPrompts++
				if firstPrompt == "" {
					firstPrompt = clipText(prompt, 80)
				}
			}
		case "PLANNER_RESPONSE":
			ps.NAssistant++
			model := strField(rec, "model")
			uncachedIn := intField(rec, "input_tokens")
			cacheRead := intField(rec, "cache_read_tokens")
			outTok := intField(rec, "output_tokens")
			ctxTotal := uncachedIn + cacheRead
			ps.TokensIn += uncachedIn
			ps.TokensCacheRead += cacheRead
			ps.TokensOut += outTok
			if ctxTotal > 0 {
				ps.ContextTokens = ctxTotal
				ps.Turns = append(ps.Turns, TurnUsage{
					Model:           model,
					InputTokens:     uncachedIn,
					OutputTokens:    outTok,
					CacheReadTokens: cacheRead,
					ContextTokens:   ctxTotal,
					AfterCompaction: compacted,
				})
				compacted = false
			}
			if tcs, ok := rec["tool_calls"].([]any); ok {
				for _, item := range tcs {
					tc, _ := item.(map[string]any)
					if tc == nil || !agyEditTools[strField(tc, "name")] {
						continue
					}
					args, _ := tc["args"].(map[string]any)
					rawPath := unquoteAgyArg(strField(args, "Path"))
					if rawPath == "" {
						continue
					}
					proj, rel := inferProjectAndRelPath(rawPath)
					if proj != "" {
						projectHits[proj]++
					}
					if rel != "" {
						editedSet[rel] = true
					}
				}
			}
		}
	}

	if len(projectHits) > 0 {
		bestProj, bestCount := "", 0
		for p, c := range projectHits {
			if c > bestCount || (c == bestCount && p < bestProj) {
				bestProj, bestCount = p, c
			}
		}
		ps.ProjectName = bestProj
		ps.ProjectID = SanitizeSlug(bestProj)
	}

	for _, t := range ps.Turns {
		ps.CostUSD += priceTurn(t)
	}
	if firstPrompt != "" {
		scrubbed, redactions := ScrubSecrets(firstPrompt)
		ps.Title = scrubbed
		ps.RedactionsCount += redactions
	} else {
		ps.Title = "(untitled Agy session)"
	}
	if ps.LastActivityTS == "" {
		ps.LastActivityTS = time.Now().UTC().Format(time.RFC3339)
	}
	for u := range unknownSet {
		ps.FmtUnknownTypes = append(ps.FmtUnknownTypes, u)
	}
	sort.Strings(ps.FmtUnknownTypes)
	for fp := range editedSet {
		ps.FilesEdited = append(ps.FilesEdited, fp)
	}
	sort.Strings(ps.FilesEdited)

	sim := SimulateHandoff(ps.Turns, DefaultHandoffPrompt, handoffAt)
	ps.EstimatedSavingsUSD = sim.SavingsUSD
	ps.RereadBreakevenTokens = sim.RereadBreakevenTokens
	return ps, nil
}

// ParseClaudeSessionFile parses a Claude Code JSONL log file.
func ParseClaudeSessionFile(path, sessionID, encodedProject string, handoffAt int) (*ParsedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseClaudeSessionReader(f, sessionID, encodedProject, handoffAt)
}

// ParseClaudeSessionReader parses a Claude Code JSONL stream.
func ParseClaudeSessionReader(r io.Reader, sessionID, encodedProject string, handoffAt int) (*ParsedSession, error) {
	ps := &ParsedSession{
		SessionID:      sessionID,
		Provider:       "claude_code",
		ProjectID:      SanitizeSlug(encodedProject),
		ProjectName:    encodedProject,
		ParentLinkKind: "none",
	}

	var (
		customTitle string
		aiTitle     string
		firstPrompt string
		compacted   bool
		seenMsgIDs  = map[string]bool{}
		unknownSet  = map[string]bool{}
		editedSet   = map[string]bool{}
	)

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), maxLineBytes)

	for sc.Scan() {
		trimmed := strings.TrimSpace(sc.Text())
		if trimmed == "" {
			continue
		}
		if m := typePrefixRe.FindStringSubmatch(trimmed); len(m) == 2 {
			if skipRecordTypes[m[1]] {
				continue
			}
		}
		if len(trimmed) > 200 && strings.Contains(trimmed[:200], `"attachment":{`) {
			continue
		}

		var rec map[string]any
		if err := json.Unmarshal([]byte(trimmed), &rec); err != nil {
			ps.FmtBrokenCount++
			continue
		}
		ps.FmtRecords++

		recType := strField(rec, "type")
		if recType != "" && !knownRecordTypes[recType] {
			ps.FmtUnknownCount++
			unknownSet[recType] = true
		}

		if ts := strField(rec, "timestamp"); ts != "" {
			ps.LastActivityTS = ts
		}
		if cwd := strField(rec, "cwd"); cwd != "" && ps.Cwd == "" {
			ps.Cwd = cwd
			base := filepath.Base(strings.ReplaceAll(cwd, "\\", "/"))
			if base != "" && base != "." && base != "/" {
				ps.ProjectName = base
				ps.ProjectID = SanitizeSlug(base)
			}
		}
		if br := strField(rec, "gitBranch"); br != "" {
			ps.GitBranch = br
		}

		switch recType {
		case "custom-title":
			if t := strField(rec, "customTitle"); t != "" {
				customTitle = t
			}
		case "ai-title":
			if t := strField(rec, "aiTitle"); t != "" {
				aiTitle = t
			}
		case "derived-from":
			if pid := strField(rec, "sessionId"); pid != "" && pid != sessionID {
				ps.ParentSessionID = pid
				ps.ParentLinkKind = "fork"
			}
		case "cost-state":
			if c := floatField(rec, "totalCostUsd"); c > ps.CostUSD {
				ps.CostUSD = c
			}
		case "system":
			if strField(rec, "subtype") == "compact_boundary" {
				ps.NCompactions++
				compacted = true
			}
		case "user":
			if prompt := extractHumanPrompt(rec); prompt != "" {
				ps.NPrompts++
				if firstPrompt == "" {
					firstPrompt = clipText(prompt, 80)
				}
			}
		case "assistant":
			if boolField(rec, "isSidechain") {
				continue
			}
			msg, _ := rec["message"].(map[string]any)
			if msg == nil {
				continue
			}
			for _, fp := range extractEditedFiles(msg["content"], ps.Cwd) {
				editedSet[fp] = true
			}
			mid := strField(msg, "id")
			if mid != "" {
				if seenMsgIDs[mid] {
					continue
				}
				seenMsgIDs[mid] = true
			}
			ps.NAssistant++
			model := strField(msg, "model")
			if usage, ok := msg["usage"].(map[string]any); ok {
				inTok := intField(usage, "input_tokens")
				outTok := intField(usage, "output_tokens")
				readTok := intField(usage, "cache_read_input_tokens")
				writeTok := intField(usage, "cache_creation_input_tokens")
				ctxTok := inTok + readTok + writeTok
				ps.TokensIn += inTok
				ps.TokensOut += outTok
				ps.TokensCacheRead += readTok
				ps.TokensCacheWrite += writeTok
				if ctxTok > 0 {
					ps.ContextTokens = ctxTok
					ps.Turns = append(ps.Turns, TurnUsage{
						Model:           model,
						InputTokens:     inTok,
						OutputTokens:    outTok,
						CacheReadTokens: readTok,
						CacheWrite:      writeTok,
						ContextTokens:   ctxTok,
						AfterCompaction: compacted,
					})
					compacted = false
				}
			}
		}
	}

	if ps.CostUSD == 0 && len(ps.Turns) > 0 {
		for _, t := range ps.Turns {
			ps.CostUSD += priceTurn(t)
		}
	}

	rawTitle := "(untitled)"
	if customTitle != "" {
		rawTitle = customTitle
	} else if aiTitle != "" {
		rawTitle = aiTitle
	} else if firstPrompt != "" {
		rawTitle = firstPrompt
	}
	scrubbed, redactions := ScrubSecrets(rawTitle)
	ps.Title = scrubbed
	ps.RedactionsCount += redactions

	if ps.LastActivityTS == "" {
		ps.LastActivityTS = time.Now().UTC().Format(time.RFC3339)
	}
	for u := range unknownSet {
		ps.FmtUnknownTypes = append(ps.FmtUnknownTypes, u)
	}
	sort.Strings(ps.FmtUnknownTypes)
	for fp := range editedSet {
		ps.FilesEdited = append(ps.FilesEdited, fp)
	}
	sort.Strings(ps.FilesEdited)

	sim := SimulateHandoff(ps.Turns, DefaultHandoffPrompt, handoffAt)
	ps.EstimatedSavingsUSD = sim.SavingsUSD
	ps.RereadBreakevenTokens = sim.RereadBreakevenTokens
	return ps, nil
}

// SimulateHandoff models counterfactual savings if the session had been handed off past threshold.
func SimulateHandoff(turns []TurnUsage, handoffPromptTokens, threshold int) HandoffSimulation {
	if len(turns) == 0 || threshold <= 0 {
		return HandoffSimulation{}
	}
	reached := false
	for _, t := range turns {
		if t.ContextTokens >= threshold {
			reached = true
			break
		}
	}
	if !reached {
		return HandoffSimulation{}
	}

	// A fresh handoff session only carries the fixed system/project prompt (capped at threshold/4),
	// never an already-bloated resumed first turn that would trigger runaway per-turn handoffs.
	base := turns[0].ContextTokens
	for _, t := range turns {
		if t.ContextTokens > 0 && t.ContextTokens < base {
			base = t.ContextTokens
		}
	}
	maxBase := threshold / 4
	if base > maxBase {
		base = maxBase
	}
	start := base + handoffPromptTokens
	if start >= threshold/2 {
		start = threshold / 2
	}
	offset := 0
	var actual, counter, summaries, writes, rereadWeight float64
	handoffs := 0
	firstAt := -1
	carried := false

	for i, t := range turns {
		if t.AfterCompaction {
			offset = 0
			carried = false
		}
		pr := lookupPrice(t.Model)
		if t.ContextTokens-offset >= threshold {
			offset = t.ContextTokens - start
			if offset < 0 {
				offset = 0
			}
			handoffs++
			if firstAt == -1 {
				firstAt = i
			}
			summaries += (float64(t.ContextTokens) * CharsPerToken / 1000.0) * summaryPricePerKChar
			writes += float64(start) * pr.WritePerM / 1e6
			rereadWeight += pr.WritePerM / 1e6
			carried = true
			continue
		}
		if firstAt == -1 {
			continue
		}
		if carried {
			rereadWeight += pr.ReadPerM / 1e6
		}
		drop := offset
		maxDrop := t.ContextTokens - start
		if maxDrop < 0 {
			maxDrop = 0
		}
		if drop > maxDrop {
			drop = maxDrop
		}
		actual += priceTurn(t)
		counter += priceTurn(lighterTurn(t, drop))
	}

	totalCounter := counter + summaries + writes
	savings := actual - totalCounter
	breakeven := 0
	if savings > 0 && rereadWeight > 0 {
		breakeven = int(math.Floor(savings / rereadWeight))
	}
	return HandoffSimulation{
		Handoffs:              handoffs,
		ActualCostUSD:         round4(actual),
		CounterfactualCostUSD: round4(totalCounter),
		SavingsUSD:            round4(savings),
		RereadBreakevenTokens: breakeven,
	}
}

type quirebookProjectFile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SharePolicy string `json:"share_policy"`
	ShowCosts   bool   `json:"show_costs"`
	WipLimit    int    `json:"wip_limit"`
}

// AuditProjectsDir measures fixed-context token tax (AGENTS/CLAUDE/GEMINI/MEMORY.md)
// for each repository directory under rootDir.
func AuditProjectsDir(rootDir string) ([]map[string]any, error) {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return nil, err
	}
	var audits []map[string]any
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		projPath := filepath.Join(rootDir, e.Name())
		totalBytes := 0
		var foundFiles []string
		for _, cf := range contextFileNames {
			p := filepath.Join(projPath, cf)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				totalBytes += int(st.Size())
				foundFiles = append(foundFiles, cf)
			}
		}
		nestedClaude := filepath.Join(projPath, ".claude", "CLAUDE.md")
		if st, err := os.Stat(nestedClaude); err == nil && !st.IsDir() {
			totalBytes += int(st.Size())
			foundFiles = append(foundFiles, ".claude/CLAUDE.md")
		}
		cursorRules := filepath.Join(projPath, ".cursorrules")
		if st, err := os.Stat(cursorRules); err == nil && !st.IsDir() {
			totalBytes += int(st.Size())
			foundFiles = append(foundFiles, ".cursorrules")
		}
		cursorRulesDir := filepath.Join(projPath, ".cursor", "rules")
		if ruleEntries, err := os.ReadDir(cursorRulesDir); err == nil {
			for _, re := range ruleEntries {
				if re.IsDir() {
					continue
				}
				name := re.Name()
				if strings.HasSuffix(name, ".mdc") || strings.HasSuffix(name, ".md") {
					if st, err := re.Info(); err == nil {
						totalBytes += int(st.Size())
						foundFiles = append(foundFiles, ".cursor/rules/"+name)
					}
				}
			}
		}

		estTokens := int(float64(totalBytes) / CharsPerToken)
		projID := SanitizeSlug(e.Name())
		projName := e.Name()
		teamPolicy := "review"
		showCosts := false
		wipLimit := 3

		if raw, err := os.ReadFile(filepath.Join(projPath, ".quirebook", "project.json")); err == nil {
			var cfg quirebookProjectFile
			if json.Unmarshal(raw, &cfg) == nil {
				if cfg.ID != "" {
					projID = SanitizeSlug(cfg.ID)
				}
				if cfg.Name != "" {
					projName = cfg.Name
				}
				if cfg.SharePolicy == "off" || cfg.SharePolicy == "review" || cfg.SharePolicy == "auto" {
					teamPolicy = cfg.SharePolicy
				}
				showCosts = cfg.ShowCosts
				if cfg.WipLimit >= 0 {
					wipLimit = cfg.WipLimit
				}
			}
		}

		audits = append(audits, map[string]any{
			"project_id":            projID,
			"project_name":          projName,
			"team_share_policy":     teamPolicy,
			"local_policy_override": "follow",
			"show_costs":            showCosts,
			"wip_limit":             wipLimit,
			"fixed_context_bytes":   totalBytes,
			"fixed_context_tokens":  estTokens,
			"heavy_context_warning": estTokens > HeavyContextTokens,
			"files_audited_csv":     strings.Join(foundFiles, ","),
			"stale_days":            14,
		})
	}
	return audits, nil
}

// ScrubSecrets deterministically replaces known secret/token patterns with [redacted].
func ScrubSecrets(input string) (string, int) {
	redactions := 0
	out := input
	for _, rx := range secretRegexes {
		matches := rx.FindAllStringIndex(out, -1)
		if len(matches) > 0 {
			redactions += len(matches)
			out = rx.ReplaceAllString(out, "[redacted]")
		}
	}
	assignedMatches := assignedSecretRe.FindAllStringIndex(out, -1)
	if len(assignedMatches) > 0 {
		redactions += len(assignedMatches)
		out = assignedSecretRe.ReplaceAllString(out, "${1}${2}${3}[redacted]")
	}
	return out, redactions
}

// ShortHash returns a deterministic anonymous identifier ("<prefix>-<8hex>") using SHA-256.
func ShortHash(prefix, raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return prefix + "-" + hex.EncodeToString(sum[:4])
}

// AnonymizeProjectSlug maps a project identifier/name into a deterministic hash ("proj-<8hex>")
// so sessions and ProjectContextAudit rows remain correlated without exposing repository or client names.
func AnonymizeProjectSlug(projectID, projectName string) string {
	key := SanitizeSlug(projectID)
	if key == "default" && strings.TrimSpace(projectName) != "" {
		key = SanitizeSlug(projectName)
	}
	return ShortHash("proj", key)
}

// ConversationHashID reuses the agent's own UUID/hex conversation ID directly when safe,
// or deterministically hashes non-UUID session identifiers so no human text can leak.
func ConversationHashID(sessionID string) string {
	s := strings.TrimSpace(sessionID)
	if convUUIDRe.MatchString(s) {
		return strings.ToLower(s)
	}
	return ShortHash("conv", s)
}

// ApplyStrictPrivacy strips all human-authored text, repository/client names, git branch names,
// and edited file paths from a ParsedSession, reusing the agent's conversation hash as the title
// so the user can still match recommendations back to local sessions.
func (ps *ParsedSession) ApplyStrictPrivacy() {
	safeSID := ConversationHashID(ps.SessionID)
	ps.SessionID = safeSID
	if strings.HasPrefix(safeSID, "conv-") {
		ps.Title = safeSID
	} else {
		ps.Title = "conv:" + safeSID
	}
	if strings.TrimSpace(ps.ParentSessionID) != "" {
		ps.ParentSessionID = ConversationHashID(ps.ParentSessionID)
	}
	anonProj := AnonymizeProjectSlug(ps.ProjectID, ps.ProjectName)
	ps.ProjectID = anonProj
	ps.ProjectName = anonProj
	ps.Cwd = ""
	ps.GitBranch = ""
	ps.FilesEdited = nil
}

// DefaultMachineID returns a sanitized hostname identifier.
func DefaultMachineID() string {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "workstation"
	}
	return SanitizeSlug(h)
}

// SanitizeSlug normalizes an identifier into a safe lowercase slug.
func SanitizeSlug(raw string) string {
	s := slugCleanRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-")
	s = strings.Trim(s, "-_")
	if s == "" {
		return "default"
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

func lighterTurn(t TurnUsage, drop int) TurnUsage {
	out := t
	take := minInt(out.CacheReadTokens, drop)
	out.CacheReadTokens -= take
	drop -= take

	take = minInt(out.CacheWrite, drop)
	out.CacheWrite -= take
	drop -= take

	take = minInt(out.InputTokens, drop)
	out.InputTokens -= take
	return out
}

func lookupPrice(model string) ModelPrice {
	low := strings.ToLower(model)
	switch {
	case strings.Contains(low, "opus"):
		return modelPrices["opus"]
	case strings.Contains(low, "haiku"):
		return modelPrices["haiku"]
	case strings.Contains(low, "sonnet"):
		return modelPrices["sonnet"]
	case strings.Contains(low, "flash"):
		return modelPrices["gemini-flash"]
	case strings.Contains(low, "gemini") || strings.Contains(low, "neon") || strings.Contains(low, "hydrogen"):
		return modelPrices["gemini-pro"]
	case strings.Contains(low, "codex") || strings.Contains(low, "gpt-5") || strings.Contains(low, "gpt-4"):
		return modelPrices["codex"]
	case strings.HasPrefix(low, "o1") || strings.HasPrefix(low, "o3") || strings.HasPrefix(low, "o4"):
		return modelPrices["o-series"]
	default:
		return modelPrices["default"]
	}
}

func priceTurn(t TurnUsage) float64 {
	p := lookupPrice(t.Model)
	return (float64(t.InputTokens)*p.InputPerM +
		float64(t.OutputTokens)*p.OutputPerM +
		float64(t.CacheReadTokens)*p.ReadPerM +
		float64(t.CacheWrite)*p.WritePerM) / 1e6
}

func extractAgyUserRequest(raw string) string {
	if m := userReqTagRe.FindStringSubmatch(raw); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(raw)
}

func unquoteAgyArg(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var unq string
		if json.Unmarshal([]byte(s), &unq) == nil {
			return unq
		}
		return strings.Trim(s, `"`)
	}
	return s
}

func isAbsAnyOS(p string) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	return len(p) >= 3 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' && p[2] == '/'
}

func inferProjectAndRelPath(absPath string) (string, string) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(absPath), "\\", "/")
	for strings.Contains(cleaned, "//") && !strings.HasPrefix(cleaned, "//") {
		cleaned = strings.ReplaceAll(cleaned, "//", "/")
	}
	low := strings.ToLower(cleaned)
	for _, marker := range workspaceMarkers {
		if idx := strings.Index(low, marker); idx >= 0 {
			rest := cleaned[idx+len(marker):]
			parts := strings.SplitN(rest, "/", 2)
			if len(parts) == 2 && parts[0] != "" {
				return parts[0], parts[1]
			}
			if len(parts) == 1 && parts[0] != "" {
				return parts[0], parts[0]
			}
		}
	}
	// Fallback: use parent directory if not hidden/system or drive root
	slashParts := strings.Split(strings.TrimRight(cleaned, "/"), "/")
	base := slashParts[len(slashParts)-1]
	if len(slashParts) >= 2 {
		dir := slashParts[len(slashParts)-2]
		if dir != "" && dir != "." && !strings.HasPrefix(dir, ".") && !strings.HasSuffix(dir, ":") {
			return dir, base
		}
	}
	return "", base
}

func extractHumanPrompt(rec map[string]any) string {
	if boolField(rec, "isMeta") || boolField(rec, "isSidechain") || boolField(rec, "isCompactSummary") {
		return ""
	}
	if origin, ok := rec["origin"].(map[string]any); ok {
		if kind := strField(origin, "kind"); kind != "" && kind != "human" {
			return ""
		}
	}
	msg, _ := rec["message"].(map[string]any)
	if msg == nil {
		return ""
	}
	if isToolResultContent(msg["content"]) {
		return ""
	}
	txt := strings.TrimSpace(extractTextBlocks(msg["content"]))
	if txt == "" {
		return ""
	}
	for _, p := range notHumanPrefixes {
		if strings.HasPrefix(txt, p) {
			return ""
		}
	}
	return txt
}

func isToolResultContent(content any) bool {
	arr, ok := content.([]any)
	if !ok {
		return false
	}
	for _, item := range arr {
		if b, ok := item.(map[string]any); ok && strField(b, "type") == "tool_result" {
			return true
		}
	}
	return false
}

func extractTextBlocks(content any) string {
	if s, ok := content.(string); ok {
		return s
	}
	arr, ok := content.([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, item := range arr {
		if b, ok := item.(map[string]any); ok && strField(b, "type") == "text" {
			if t := strField(b, "text"); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func extractEditedFiles(content any, cwd string) []string {
	arr, ok := content.([]any)
	if !ok {
		return nil
	}
	var files []string
	for _, item := range arr {
		b, ok := item.(map[string]any)
		if !ok || strField(b, "type") != "tool_use" {
			continue
		}
		if !editToolNames[strField(b, "name")] {
			continue
		}
		inp, _ := b["input"].(map[string]any)
		fp := strField(inp, "file_path")
		if fp == "" {
			fp = strField(inp, "path")
		}
		if fp == "" {
			continue
		}
		fp = normalizeRelPath(fp, cwd)
		if fp == "" {
			continue
		}
		files = append(files, fp)
	}
	return files
}

func readLiveClaudeSessions(sessionsDir string) map[string]bool {
	live := map[string]bool{}
	entries, err := os.ReadDir(sessionsDir)
	if err != nil {
		return live
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(sessionsDir, e.Name()))
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) == nil {
			if sid := strField(doc, "sessionId"); sid != "" {
				live[sid] = true
			}
		}
	}
	return live
}

func clipText(s string, maxChars int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return string(runes[:maxChars-1]) + "…"
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func boolField(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if v, ok := m[key].(bool); ok {
		return v
	}
	return false
}

func intField(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	default:
		return 0
	}
}

func floatField(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	default:
		return 0
	}
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
