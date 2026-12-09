// Profile: ai-safe
// bindu-quirebook-plugin — Integrated Bindu BPR Plugin (Go) for MAS-Quirebook
//
// Runs natively inside Bindu's managed BPR plugin runtime (zero standalone binaries):
//   1. OnEvent("AgentSessionScanRequest") / OnTrigger("scheduled-scan"):
//      - Streams local coding-agent session logs (~/.claude/projects/*/*.jsonl), skipping heavy
//        blob lines unread, tracking schema format drift (fmt_unknown_count, fmt_broken_count),
//        simulating counterfactual handoff savings (handoff_bench), and emitting RawSessionDelta.
//      - Audits fixed-context weight (AGENTS.md, CLAUDE.md, GEMINI.md, MEMORY.md) across
//        repositories in solutions_dir and emits ProjectContextAudit@1.0.0.
//   2. OnEvent("SessionTranscriptExtractRequest"):
//      - Reads a local session JSONL, deterministically scrubs well-known secret formats with
//        [redacted], compacts the timeline to token budget, and emits transient
//        RawSessionTranscriptDigest@1.0.0 (persist=false) for local Ollama summarization.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"bindunet/sdk"
)

const (
	charsPerToken        = 3.5
	heavyContextTokens   = 2500
	defaultHandoffAt     = 200000
	defaultHandoffPrompt = 3000
	summaryPricePerKChar = 0.0003
	maxLineBytes         = 16 * 1024 * 1024 // 16 MiB streaming buffer
)

var (
	typePrefixRe = regexp.MustCompile(`^\{"type":"([a-z-]+)"`)

	skipRecordTypes = map[string]bool{
		"api-request-blob":     true,
		"api-request-shape":    true,
		"api-request":          true,
		"api-request-route":    true,
		"file-history-snapshot": true,
		"data-flow-records":    true,
		"data-flow-incomplete": true,
		"atis-latch":           true,
		"session-owner":        true,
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

	secretRegexes = []*regexp.Regexp{
		regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{30,}`),
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}`),
		regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`),
		regexp.MustCompile(`\bAQ\.[0-9A-Za-z._-]{35,}\b`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
	}

	assignedSecretRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)(\s*[:=]\s*)(["']?)[^\s"',;]{4,}`)
	slugCleanRe      = regexp.MustCompile(`[^a-z0-9\-_]+`)
	userReqTagRe     = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)

	agyKnownRecordTypes = map[string]bool{
		"USER_INPUT": true, "PLANNER_RESPONSE": true, "GENERIC": true,
		"SYSTEM_MESSAGE": true, "CHECKPOINT": true, "ERROR_MESSAGE": true,
		"SYSTEM": true, "TOOL_RESULT": true, "METADATA": true,
	}
	agyEditTools = map[string]bool{
		"write_file": true, "edit_file": true,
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

// QuirebookPlugin is the native Bindu BPR plugin.
type QuirebookPlugin struct{}

func NewQuirebookPlugin() *QuirebookPlugin {
	return &QuirebookPlugin{}
}

func (p *QuirebookPlugin) Handshake() sdk.HandshakeInfo {
	return sdk.HandshakeInfo{
		Inputs:  []string{"AgentSessionScanRequest", "SessionTranscriptExtractRequest"},
		Outputs: []string{"RawSessionDelta", "ProjectContextAudit", "RawSessionTranscriptDigest"},
		Capabilities: []string{
			"timer:cron",
			"error:event",
		},
		Language: "go",
	}
}

func (p *QuirebookPlugin) OnTrigger(ctx *sdk.Context, trigger sdk.Trigger) ([]sdk.Message, error) {
	home, _ := os.UserHomeDir()
	claudeDir := strings.TrimSpace(os.Getenv("QUIREBOOK_CLAUDE_DIR"))
	if claudeDir == "" && home != "" {
		claudeDir = filepath.Join(home, ".claude")
	}
	agyDir := strings.TrimSpace(os.Getenv("QUIREBOOK_AGY_DIR"))
	if agyDir == "" && home != "" {
		agyDir = filepath.Join(home, ".gemini", "antigravity-cli", "brain")
	}
	codexDir := strings.TrimSpace(os.Getenv("QUIREBOOK_CODEX_DIR"))
	if codexDir == "" {
		codexDir = strings.TrimSpace(os.Getenv("CODEX_HOME"))
	}
	if codexDir == "" && home != "" {
		codexDir = filepath.Join(home, ".codex")
	}
	cursorDir := strings.TrimSpace(os.Getenv("QUIREBOOK_CURSOR_DIR"))
	if cursorDir == "" && home != "" {
		cursorDir = filepath.Join(home, ".cursor")
	}
	solutionsDir := strings.TrimSpace(os.Getenv("QUIREBOOK_SOLUTIONS_DIR"))
	if solutionsDir == "" && home != "" {
		solutionsDir = filepath.Join(home, "solutions")
	}
	return p.runScan(defaultMachineID(), defaultAuthorID(), claudeDir, agyDir, codexDir, cursorDir, solutionsDir, defaultHandoffAt)
}

func (p *QuirebookPlugin) OnEvent(ctx *sdk.Context, event sdk.Event) ([]sdk.Message, error) {
	switch event.MessageType {
	case "AgentSessionScanRequest":
		return p.handleScanRequest(event.Payload)
	case "SessionTranscriptExtractRequest":
		return p.handleTranscriptExtract(event.Payload)
	default:
		return nil, nil
	}
}

func (p *QuirebookPlugin) handleScanRequest(pl map[string]any) ([]sdk.Message, error) {
	home, _ := os.UserHomeDir()
	machineID := strings.TrimSpace(strField(pl, "machine_id"))
	if machineID == "" {
		machineID = defaultMachineID()
	}
	authorID := strings.TrimSpace(strField(pl, "author_id"))
	if authorID == "" {
		authorID = defaultAuthorID()
	}
	claudeDir := strings.TrimSpace(strField(pl, "claude_dir"))
	if claudeDir == "" && home != "" {
		claudeDir = filepath.Join(home, ".claude")
	}
	agyDir := strings.TrimSpace(strField(pl, "agy_dir"))
	if agyDir == "" && home != "" {
		agyDir = filepath.Join(home, ".gemini", "antigravity-cli", "brain")
	}
	codexDir := strings.TrimSpace(strField(pl, "codex_dir"))
	if codexDir == "" {
		codexDir = strings.TrimSpace(os.Getenv("CODEX_HOME"))
	}
	if codexDir == "" && home != "" {
		codexDir = filepath.Join(home, ".codex")
	}
	cursorDir := strings.TrimSpace(strField(pl, "cursor_dir"))
	if cursorDir == "" && home != "" {
		cursorDir = filepath.Join(home, ".cursor")
	}
	solutionsDir := strings.TrimSpace(strField(pl, "solutions_dir"))
	if solutionsDir == "" && home != "" {
		solutionsDir = filepath.Join(home, "solutions")
	}
	threshold := intField(pl, "handoff_threshold_tokens")
	if threshold < 10000 {
		threshold = defaultHandoffAt
	}
	return p.runScan(machineID, authorID, claudeDir, agyDir, codexDir, cursorDir, solutionsDir, threshold)
}

func (p *QuirebookPlugin) runScan(machineID, authorID, claudeDir, agyDir, codexDir, cursorDir, solutionsDir string, handoffAt int) ([]sdk.Message, error) {
	var out []sdk.Message

	// 1. Audit fixed-context files across solutions_dir repositories
	if solutionsDir != "" {
		audits, err := AuditSolutionsDir(solutionsDir)
		if err == nil {
			for _, a := range audits {
				out = append(out, sdk.Message{
					Type:    "ProjectContextAudit",
					Payload: a,
				})
			}
		}
	}

	// 2. Scan Claude Code JSONL sessions (if directory exists)
	if claudeDir != "" {
		projectsPath := filepath.Join(claudeDir, "projects")
		entries, err := os.ReadDir(projectsPath)
		if err == nil {
			liveSessions := readLiveClaudeSessions(filepath.Join(claudeDir, "sessions"))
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
					sid := strings.TrimSuffix(f.Name(), ".jsonl")
					parsed, err := ParseClaudeSessionFile(fullPath, sid, entry.Name(), handoffAt)
					if err != nil {
						continue
					}
					if parsed.NPrompts == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
						continue
					}
					out = append(out, sessionDeltaMessage(parsed, machineID, authorID, liveSessions[parsed.SessionID]))
				}
			}
		}
	}

	// 3. Scan Agy / Antigravity CLI sessions (~/.gemini/antigravity-cli/brain/<id>/.system_generated/logs/transcript.jsonl)
	if agyDir != "" {
		entries, err := os.ReadDir(agyDir)
		if err == nil {
			for _, entry := range entries {
				if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
					continue
				}
				tPath := filepath.Join(agyDir, entry.Name(), ".system_generated", "logs", "transcript.jsonl")
				st, err := os.Stat(tPath)
				if err != nil || st.IsDir() {
					continue
				}
				parsed, err := ParseAgySessionFile(tPath, entry.Name(), handoffAt)
				if err != nil {
					continue
				}
				if parsed.NPrompts == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
					continue
				}
				isLive := time.Since(st.ModTime()) < 5*time.Minute
				out = append(out, sessionDeltaMessage(parsed, machineID, authorID, isLive))
			}
		}
	}

	// 4. Scan OpenAI Codex CLI sessions (~/.codex/sessions/**/rollout-*.jsonl and archived_sessions/)
	if codexDir != "" {
		for _, sub := range []string{"sessions", "archived_sessions"} {
			walkRoot := filepath.Join(codexDir, sub)
			_ = filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
					return nil
				}
				st, statErr := d.Info()
				if statErr != nil {
					return nil
				}
				fallbackSID := strings.TrimSuffix(d.Name(), ".jsonl")
				parsed, parseErr := ParseCodexSessionFile(path, fallbackSID, handoffAt)
				if parseErr != nil {
					return nil
				}
				if parsed.NPrompts == 0 && parsed.NAssistant == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
					return nil
				}
				isLive := sub == "sessions" && time.Since(st.ModTime()) < 5*time.Minute
				out = append(out, sessionDeltaMessage(parsed, machineID, authorID, isLive))
				return nil
			})
		}
	}

	// 5. Scan Cursor agent transcripts (~/.cursor/projects/<slug>/agent-transcripts/<id>/<id>.jsonl)
	if cursorDir != "" {
		cursorProjects := filepath.Join(cursorDir, "projects")
		if entries, err := os.ReadDir(cursorProjects); err == nil {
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
					sid := strings.TrimSuffix(d.Name(), ".jsonl")
					parsed, parseErr := ParseCursorSessionFile(path, sid, projSlug, st.ModTime(), handoffAt)
					if parseErr != nil {
						return nil
					}
					if parsed.NPrompts == 0 && parsed.NAssistant == 0 && parsed.FmtBrokenCount == 0 && parsed.FmtUnknownCount == 0 {
						return nil
					}
					isLive := time.Since(st.ModTime()) < 5*time.Minute
					out = append(out, sessionDeltaMessage(parsed, machineID, authorID, isLive))
					return nil
				})
			}
		}
	}

	return out, nil
}

func sessionDeltaMessage(parsed *ParsedSession, machineID, authorID string, isLive bool) sdk.Message {
	return sdk.Message{
		Type: "RawSessionDelta",
		Payload: map[string]any{
			"session_id":                    parsed.SessionID,
			"provider":                      parsed.Provider,
			"project_id":                    parsed.ProjectID,
			"project_name":                  parsed.ProjectName,
			"machine_id":                    machineID,
			"author_id":                     authorID,
			"author_name":                   authorID,
			"title":                         parsed.Title,
			"git_branch":                    parsed.GitBranch,
			"status_hint":                   "in_progress",
			"is_live":                       isLive,
			"n_prompts":                     parsed.NPrompts,
			"n_assistant":                   parsed.NAssistant,
			"n_compactions":                 parsed.NCompactions,
			"tokens_in":                     parsed.TokensIn,
			"tokens_out":                    parsed.TokensOut,
			"tokens_cache_read":             parsed.TokensCacheRead,
			"tokens_cache_write":            parsed.TokensCacheWrite,
			"context_tokens":                parsed.ContextTokens,
			"cost_usd":                      round4(parsed.CostUSD),
			"estimated_handoff_savings_usd": round4(parsed.EstimatedSavingsUSD),
			"reread_breakeven_tokens":       parsed.RereadBreakevenTokens,
			"parent_session_id":             parsed.ParentSessionID,
			"parent_link_kind":              parsed.ParentLinkKind,
			"files_edited_csv":              strings.Join(parsed.FilesEdited, ","),
			"last_activity_ts":              parsed.LastActivityTS,
			"fmt_records":                   parsed.FmtRecords,
			"fmt_unknown_count":             parsed.FmtUnknownCount,
			"fmt_broken_count":              parsed.FmtBrokenCount,
			"fmt_unknown_types_csv":         strings.Join(parsed.FmtUnknownTypes, ","),
			"is_private":                    false,
		},
	}
}

// =========================================================================
// 1b. NATIVE AGY / ANTIGRAVITY CLI SESSION PARSER
// =========================================================================

func ParseAgySessionFile(path, sessionID string, handoffAt int) (*ParsedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseAgySessionReader(f, sessionID, handoffAt)
}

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

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), maxLineBytes)

	for scanner.Scan() {
		trimmed := strings.TrimSpace(scanner.Text())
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
			rawContent := strField(rec, "content")
			prompt := extractAgyUserRequest(rawContent)
			if prompt != "" {
				ps.NPrompts++
				if firstPrompt == "" {
					firstPrompt = clipText(prompt, 80)
				}
			}
		case "PLANNER_RESPONSE":
			ps.NAssistant++
			model := strField(rec, "model")
			// In Agy transcript.jsonl, input_tokens is uncached input and cache_read_tokens is cached input.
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
			// Extract edited files & infer project from write_file / edit_file tool calls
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
		ps.ProjectID = sanitizeSlug(bestProj)
	}

	for _, t := range ps.Turns {
		ps.CostUSD += priceTurn(t)
	}
	if firstPrompt != "" {
		ps.Title = firstPrompt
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

	sim := SimulateHandoff(ps.Turns, defaultHandoffPrompt, handoffAt)
	ps.EstimatedSavingsUSD = sim.SavingsUSD
	ps.RereadBreakevenTokens = sim.RereadBreakevenTokens

	return ps, nil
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

func inferProjectAndRelPath(absPath string) (string, string) {
	cleaned := filepath.Clean(absPath)
	marker := "/solutions/"
	if idx := strings.Index(cleaned, marker); idx >= 0 {
		rest := cleaned[idx+len(marker):]
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 && parts[0] != "" {
			return parts[0], parts[1]
		}
		if len(parts) == 1 && parts[0] != "" {
			return parts[0], parts[0]
		}
	}
	return "", filepath.Base(cleaned)
}

// =========================================================================
// 1. STREAMING JSONL PARSER + FORMAT DRIFT SENTINEL
// =========================================================================

func ParseClaudeSessionFile(path, sessionID, encodedProject string, handoffAt int) (*ParsedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseClaudeSessionReader(f, sessionID, encodedProject, handoffAt)
}

func ParseClaudeSessionReader(r io.Reader, sessionID, encodedProject string, handoffAt int) (*ParsedSession, error) {
	ps := &ParsedSession{
		SessionID:      sessionID,
		Provider:       "claude_code",
		ProjectID:      sanitizeSlug(encodedProject),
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

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), maxLineBytes)

	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		// Fast-path skip of massive blob lines without JSON unmarshaling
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
			base := filepath.Base(cwd)
			if base != "" && base != "." && base != "/" {
				ps.ProjectName = base
				ps.ProjectID = sanitizeSlug(base)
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
			// Track edited files from Edit/Write tool_use blocks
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

	if customTitle != "" {
		ps.Title = customTitle
	} else if aiTitle != "" {
		ps.Title = aiTitle
	} else if firstPrompt != "" {
		ps.Title = firstPrompt
	} else {
		ps.Title = "(untitled)"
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

	// Run counterfactual handoff benchmark
	sim := SimulateHandoff(ps.Turns, defaultHandoffPrompt, handoffAt)
	ps.EstimatedSavingsUSD = sim.SavingsUSD
	ps.RereadBreakevenTokens = sim.RereadBreakevenTokens

	return ps, nil
}

// =========================================================================
// 2. COUNTERFACTUAL HANDOFF FINOPS SIMULATOR (handoff_bench in Go)
// =========================================================================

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
			summaries += (float64(t.ContextTokens) * charsPerToken / 1000.0) * summaryPricePerKChar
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

// =========================================================================
// 3. FIXED-CONTEXT TOKEN TAX AUDITOR (AGENTS.md / CLAUDE.md / GEMINI.md / MEMORY.md)
// =========================================================================

type quirebookProjectFile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SharePolicy string `json:"share_policy"`
	ShowCosts   bool   `json:"show_costs"`
	WipLimit    int    `json:"wip_limit"`
}

func AuditSolutionsDir(rootDir string) ([]map[string]any, error) {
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
		// Check nested .claude/CLAUDE.md and Cursor rules as well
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

		estTokens := int(float64(totalBytes) / charsPerToken)
		projID := sanitizeSlug(e.Name())
		projName := e.Name()
		teamPolicy := "review"
		showCosts := false
		wipLimit := 3

		// Optional .quirebook/project.json overrides
		if raw, err := os.ReadFile(filepath.Join(projPath, ".quirebook", "project.json")); err == nil {
			var cfg quirebookProjectFile
			if json.Unmarshal(raw, &cfg) == nil {
				if cfg.ID != "" {
					projID = sanitizeSlug(cfg.ID)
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
			"heavy_context_warning": estTokens > heavyContextTokens,
			"files_audited_csv":     strings.Join(foundFiles, ","),
			"stale_days":            14,
		})
	}
	return audits, nil
}

// =========================================================================
// 4. DETERMINISTIC SECRET SCRUBBER & TRANSIENT TRANSCRIPT EXTRACTOR
// =========================================================================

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

func (p *QuirebookPlugin) handleTranscriptExtract(pl map[string]any) ([]sdk.Message, error) {
	sid := strings.TrimSpace(strField(pl, "session_id"))
	pid := strings.TrimSpace(strField(pl, "project_id"))
	provider := strings.TrimSpace(strField(pl, "provider"))
	tPath := strings.TrimSpace(strField(pl, "transcript_path"))
	maxChars := intField(pl, "max_chars")
	if maxChars <= 0 {
		maxChars = 12000
	}
	if sid == "" || pid == "" || tPath == "" {
		return nil, fmt.Errorf("session_id, project_id, and transcript_path are required")
	}

	f, err := os.Open(tPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read transcript: %w", err)
	}
	defer f.Close()

	var (
		blocks   []string
		branch   string
		cwd      string
		edited   = map[string]bool{}
		events   int
	)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxLineBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if m := typePrefixRe.FindStringSubmatch(line); len(m) == 2 && skipRecordTypes[m[1]] {
			continue
		}
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) != nil {
			continue
		}
		if b := strField(rec, "gitBranch"); b != "" {
			branch = b
		}
		if c := strField(rec, "cwd"); c != "" && cwd == "" {
			cwd = c
		}
		switch strField(rec, "type") {
		case "user":
			if prompt := extractHumanPrompt(rec); prompt != "" {
				events++
				blocks = append(blocks, "### USER\n"+clipText(prompt, 1500))
			}
		case "USER_INPUT":
			if prompt := extractAgyUserRequest(strField(rec, "content")); prompt != "" {
				events++
				blocks = append(blocks, "### USER\n"+clipText(prompt, 1500))
			}
		case "assistant":
			if msg, ok := rec["message"].(map[string]any); ok {
				for _, fp := range extractEditedFiles(msg["content"], cwd) {
					edited[fp] = true
				}
				if txt := extractTextBlocks(msg["content"]); txt != "" {
					events++
					blocks = append(blocks, "### ASSISTANT\n"+clipText(txt, 800))
				}
			}
		case "PLANNER_RESPONSE":
			if tcs, ok := rec["tool_calls"].([]any); ok {
				for _, item := range tcs {
					tc, _ := item.(map[string]any)
					if tc != nil && agyEditTools[strField(tc, "name")] {
						args, _ := tc["args"].(map[string]any)
						if rawPath := unquoteAgyArg(strField(args, "Path")); rawPath != "" {
							_, rel := inferProjectAndRelPath(rawPath)
							if rel != "" {
								edited[rel] = true
							}
						}
					}
				}
			}
			if txt := strings.TrimSpace(strField(rec, "content")); txt != "" {
				events++
				blocks = append(blocks, "### ASSISTANT\n"+clipText(txt, 800))
			}
		}
	}

	compacted := compactBlocks(blocks, maxChars)
	scrubbed, redactions := ScrubSecrets(compacted)

	var editedList []string
	for fp := range edited {
		editedList = append(editedList, fp)
	}
	sort.Strings(editedList)

	return []sdk.Message{{
		Type: "RawSessionTranscriptDigest",
		Payload: map[string]any{
			"session_id":         sid,
			"project_id":         pid,
			"provider":           provider,
			"git_branch":         branch,
			"files_edited_csv":   strings.Join(editedList, ","),
			"redactions_count":   redactions,
			"events_count":       events,
			"compact_transcript": scrubbed,
		},
	}}, nil
}

func compactBlocks(blocks []string, maxChars int) string {
	joined := strings.Join(blocks, "\n\n")
	if len(joined) <= maxChars {
		return joined
	}
	headBudget := int(float64(maxChars) * 0.30)
	tailBudget := int(float64(maxChars) * 0.60)
	var head, tail []string
	size := 0
	for _, b := range blocks {
		if size+len(b) > headBudget {
			break
		}
		head = append(head, b)
		size += len(b)
	}
	size = 0
	for i := len(blocks) - 1; i >= len(head); i-- {
		if size+len(blocks[i]) > tailBudget {
			break
		}
		tail = append([]string{blocks[i]}, tail...)
		size += len(blocks[i])
	}
	midNote := fmt.Sprintf("\n[... middle %d blocks omitted for token budget ...]\n", len(blocks)-len(head)-len(tail))
	return strings.Join(head, "\n\n") + midNote + strings.Join(tail, "\n\n")
}

// =========================================================================
// 5. ZERO-LEAK FIXTURE ANONYMIZER (Stealing Quirebook's anonymize.py pattern)
// =========================================================================

// AnonymizeSessionJSONL preserves exact JSONL record shapes while replacing all
// user strings, prompts, paths, and identifiers. Returns an error if any captured
// original sensitive token (>5 chars) survives in the anonymized output.
func AnonymizeSessionJSONL(rawJSONL string) (string, error) {
	lines := strings.Split(strings.TrimSpace(rawJSONL), "\n")
	var (
		outLines   []string
		originals  = map[string]bool{}
		counter    = 0
	)
	nextToken := func(prefix string) string {
		counter++
		return fmt.Sprintf("%s_%04d", prefix, counter)
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(trimmed), &rec); err != nil {
			outLines = append(outLines, "malformed-line-fixture")
			continue
		}
		anon := anonymizeValue(rec, "", originals, nextToken)
		b, err := json.Marshal(anon)
		if err != nil {
			return "", err
		}
		outLines = append(outLines, string(b))
	}

	result := strings.Join(outLines, "\n")
	// Zero-leak verification pass: refuse output if any original secret/string survived
	for orig := range originals {
		if len(orig) >= 6 && strings.Contains(result, orig) {
			return "", fmt.Errorf("zero-leak check failed: original token %q survived anonymization", orig)
		}
	}
	return result, nil
}

func anonymizeValue(v any, key string, originals map[string]bool, next func(string) string) any {
	structuralKeys := map[string]bool{
		"type": true, "subtype": true, "role": true, "model": true, "kind": true, "name": true,
	}
	switch val := v.(type) {
	case map[string]any:
		res := make(map[string]any, len(val))
		for k, sub := range val {
			res[k] = anonymizeValue(sub, k, originals, next)
		}
		return res
	case []any:
		res := make([]any, len(val))
		for i, sub := range val {
			res[i] = anonymizeValue(sub, key, originals, next)
		}
		return res
	case string:
		if structuralKeys[key] || val == "" {
			return val
		}
		if key == "timestamp" {
			return "2026-01-01T00:00:00Z"
		}
		if len(val) >= 6 {
			originals[val] = true
		}
		if key == "cwd" || key == "file_path" {
			return "/anon/project/" + next("file")
		}
		return next("text")
	default:
		return v
	}
}

// =========================================================================
// HELPERS
// =========================================================================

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
		if cwd != "" {
			if rel, err := filepath.Rel(cwd, fp); err == nil && !strings.HasPrefix(rel, "..") {
				fp = rel
			}
		}
		// Never expose home directory prefixes in federated telemetry
		if strings.HasPrefix(fp, "/") {
			fp = filepath.Base(fp)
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

func defaultMachineID() string {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "bindu-edge-node"
	}
	return sanitizeSlug(h)
}

func defaultAuthorID() string {
	u := strings.TrimSpace(os.Getenv("USER"))
	if u == "" {
		u = "operator"
	}
	sum := sha256.Sum256([]byte(u))
	return "p-" + hex.EncodeToString(sum[:8])
}

func sanitizeSlug(raw string) string {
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
	if v, ok := m[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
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

func main() {
	plugin := NewQuirebookPlugin()
	if err := sdk.Run(plugin); err != nil {
		log.Fatalf("bindu-quirebook-plugin runtime failed: %v", err)
	}
}
