package scanner

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// =========================================================================
// OPENAI CODEX CLI ROLLOUT PARSER (~/.codex/sessions/**/rollout-*.jsonl)
// =========================================================================

// ParseCodexSessionFile parses an OpenAI Codex CLI rollout JSONL file.
func ParseCodexSessionFile(path, fallbackSessionID string, handoffAt int) (*ParsedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseCodexSessionReader(f, fallbackSessionID, handoffAt)
}

// ParseCodexSessionReader parses an OpenAI Codex CLI rollout JSONL stream.
func ParseCodexSessionReader(r io.Reader, fallbackSessionID string, handoffAt int) (*ParsedSession, error) {
	ps := &ParsedSession{
		SessionID:      fallbackSessionID,
		Provider:       "codex",
		ProjectID:      "codex-workspace",
		ProjectName:    "codex-workspace",
		ParentLinkKind: "none",
	}

	var (
		firstPrompt      string
		currentModel     = "gpt-5-codex"
		compacted        bool
		sawRespUserMsg   bool
		eventUserPrompts int
		prevTotalIn      int
		prevTotalCached  int
		prevTotalOut     int
		unknownSet       = map[string]bool{}
		editedSet        = map[string]bool{}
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

		if ts := strField(rec, "timestamp"); ts != "" {
			ps.LastActivityTS = ts
		}
		recType := strField(rec, "type")
		if recType != "" && !codexKnownRecordTypes[recType] {
			ps.FmtUnknownCount++
			unknownSet[recType] = true
		}

		pl, _ := rec["payload"].(map[string]any)
		switch recType {
		case "session_meta":
			if pl != nil {
				if sid := strField(pl, "id"); sid != "" {
					ps.SessionID = sid
				} else if sid := strField(pl, "session_id"); sid != "" {
					ps.SessionID = sid
				}
				if cwd := strField(pl, "cwd"); cwd != "" {
					applyCwdProject(ps, cwd)
				}
				if m := strField(pl, "model"); m != "" {
					currentModel = m
				}
				if gitObj, ok := pl["git"].(map[string]any); ok {
					if br := strField(gitObj, "branch"); br != "" {
						ps.GitBranch = br
					}
				}
			}

		case "turn_context":
			if pl != nil {
				if cwd := strField(pl, "cwd"); cwd != "" && ps.Cwd == "" {
					applyCwdProject(ps, cwd)
				}
				if m := strField(pl, "model"); m != "" {
					currentModel = m
				}
				if gitObj, ok := pl["git"].(map[string]any); ok {
					if br := strField(gitObj, "branch"); br != "" {
						ps.GitBranch = br
					}
				}
			}

		case "compacted":
			ps.NCompactions++
			compacted = true

		case "event_msg":
			if pl == nil {
				continue
			}
			evType := strField(pl, "type")
			switch evType {
			case "context_compacted":
				ps.NCompactions++
				compacted = true
			case "user_message":
				msg := cleanCodexPrompt(strField(pl, "message"))
				if msg != "" {
					eventUserPrompts++
					if firstPrompt == "" {
						firstPrompt = clipText(msg, 80)
					}
				}
			case "token_count":
				info, _ := pl["info"].(map[string]any)
				if info == nil {
					continue
				}
				var turnIn, turnCached, turnOut int
				if last, ok := info["last_token_usage"].(map[string]any); ok && last != nil {
					turnIn = intField(last, "input_tokens")
					turnCached = intField(last, "cached_input_tokens")
					turnOut = intField(last, "output_tokens") + intField(last, "reasoning_output_tokens")
				} else if tot, ok := info["total_token_usage"].(map[string]any); ok && tot != nil {
					curIn := intField(tot, "input_tokens")
					curCached := intField(tot, "cached_input_tokens")
					curOut := intField(tot, "output_tokens") + intField(tot, "reasoning_output_tokens")
					if curIn >= prevTotalIn {
						turnIn = curIn - prevTotalIn
					}
					if curCached >= prevTotalCached {
						turnCached = curCached - prevTotalCached
					}
					if curOut >= prevTotalOut {
						turnOut = curOut - prevTotalOut
					}
					prevTotalIn, prevTotalCached, prevTotalOut = curIn, curCached, curOut
				}
				if turnIn > 0 || turnOut > 0 {
					// In OpenAI Responses API, input_tokens includes cached_input_tokens.
					if turnCached > turnIn {
						turnCached = turnIn
					}
					uncachedIn := turnIn - turnCached
					ctxTotal := turnIn
					ps.TokensIn += uncachedIn
					ps.TokensCacheRead += turnCached
					ps.TokensOut += turnOut
					if ctxTotal > 0 {
						ps.ContextTokens = ctxTotal
						ps.Turns = append(ps.Turns, TurnUsage{
							Model:           currentModel,
							InputTokens:     uncachedIn,
							OutputTokens:    turnOut,
							CacheReadTokens: turnCached,
							ContextTokens:   ctxTotal,
							AfterCompaction: compacted,
						})
						compacted = false
					}
				}
			}

		case "response_item":
			if pl == nil {
				continue
			}
			itemType := strField(pl, "type")
			switch itemType {
			case "message":
				role := strField(pl, "role")
				if role == "user" {
					txt := cleanCodexPrompt(extractCodexContentText(pl["content"]))
					if txt != "" {
						sawRespUserMsg = true
						ps.NPrompts++
						if firstPrompt == "" {
							firstPrompt = clipText(txt, 80)
						}
					}
				} else if role == "assistant" {
					ps.NAssistant++
				}
			case "function_call", "custom_tool_call", "apply_patch_call":
				name := strField(pl, "name")
				if itemType == "apply_patch_call" && name == "" {
					name = "apply_patch"
				}
				for _, fp := range extractCodexEditedFiles(name, pl, ps.Cwd) {
					editedSet[fp] = true
				}
			}
		}
	}

	if !sawRespUserMsg && eventUserPrompts > 0 {
		ps.NPrompts = eventUserPrompts
	}
	if ps.NAssistant == 0 && len(ps.Turns) > 0 {
		ps.NAssistant = len(ps.Turns)
	}

	for _, t := range ps.Turns {
		ps.CostUSD += priceTurn(t)
	}
	if firstPrompt != "" {
		scrubbed, redactions := ScrubSecrets(firstPrompt)
		ps.Title = scrubbed
		ps.RedactionsCount += redactions
	} else {
		ps.Title = "(untitled Codex session)"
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

func applyCwdProject(ps *ParsedSession, cwd string) {
	ps.Cwd = cwd
	base := filepath.Base(strings.ReplaceAll(cwd, "\\", "/"))
	if base != "" && base != "." && base != "/" {
		ps.ProjectName = base
		ps.ProjectID = SanitizeSlug(base)
	}
}

func extractCodexContentText(content any) string {
	if s, ok := content.(string); ok {
		return s
	}
	arr, ok := content.([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, item := range arr {
		b, ok := item.(map[string]any)
		if !ok {
			continue
		}
		bt := strField(b, "type")
		if bt == "input_text" || bt == "text" || bt == "output_text" {
			if t := strField(b, "text"); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func cleanCodexPrompt(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, prefix := range []string{"<environment_context>", "<INSTRUCTIONS>", "<user_instructions>", "# AGENTS.md"} {
		if strings.HasPrefix(s, prefix) {
			return ""
		}
	}
	return s
}

func extractCodexEditedFiles(toolName string, pl map[string]any, cwd string) []string {
	var rawPaths []string
	// Extract from patch text (apply_patch in input or arguments)
	rawArgs := strField(pl, "input")
	if rawArgs == "" {
		rawArgs = strField(pl, "arguments")
	}
	if strings.Contains(rawArgs, "*** ") {
		for _, m := range codexPatchFileRe.FindAllStringSubmatch(rawArgs, -1) {
			if len(m) == 2 {
				rawPaths = append(rawPaths, strings.TrimSpace(m[1]))
			}
		}
	}
	if codexEditTools[toolName] && rawArgs != "" && strings.HasPrefix(strings.TrimSpace(rawArgs), "{") {
		var argMap map[string]any
		if json.Unmarshal([]byte(rawArgs), &argMap) == nil {
			for _, k := range []string{"path", "file_path", "target_file"} {
				if p := strField(argMap, k); p != "" {
					rawPaths = append(rawPaths, p)
				}
			}
			if patch := strField(argMap, "patch"); patch != "" {
				for _, m := range codexPatchFileRe.FindAllStringSubmatch(patch, -1) {
					if len(m) == 2 {
						rawPaths = append(rawPaths, strings.TrimSpace(m[1]))
					}
				}
			}
		}
	}

	var out []string
	for _, fp := range rawPaths {
		fp = normalizeRelPath(fp, cwd)
		if fp != "" {
			out = append(out, fp)
		}
	}
	return out
}

// =========================================================================
// CURSOR AGENT TRANSCRIPTS PARSER (~/.cursor/projects/<slug>/agent-transcripts/*/*.jsonl)
// =========================================================================

// ParseCursorSessionFile parses a Cursor agent transcript JSONL file.
func ParseCursorSessionFile(path, sessionID, projectSlug string, modTime time.Time, handoffAt int) (*ParsedSession, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseCursorSessionReader(f, sessionID, projectSlug, modTime, handoffAt)
}

// ParseCursorSessionReader parses a Cursor agent transcript JSONL stream.
// If explicit token usage fields exist (e.g. headless stream-json), uses them directly;
// otherwise estimates turn context deterministically from message text (~3.5 chars/token).
func ParseCursorSessionReader(r io.Reader, sessionID, projectSlug string, modTime time.Time, handoffAt int) (*ParsedSession, error) {
	projName := decodeProjectSlug(projectSlug)
	ps := &ParsedSession{
		SessionID:      sessionID,
		Provider:       "cursor",
		ProjectID:      SanitizeSlug(projName),
		ProjectName:    projName,
		ParentLinkKind: "none",
	}

	var (
		firstPrompt  string
		currentModel = "sonnet"
		cumChars     int
		hasExactTok  bool
		unknownSet   = map[string]bool{}
		editedSet    = map[string]bool{}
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

		if ts := strField(rec, "timestamp"); ts != "" {
			ps.LastActivityTS = ts
		}
		if cwd := strField(rec, "cwd"); cwd != "" && ps.Cwd == "" {
			applyCwdProject(ps, cwd)
		}
		if br := strField(rec, "gitBranch"); br != "" {
			ps.GitBranch = br
		}
		if m := strField(rec, "model"); m != "" {
			currentModel = m
		}

		role := strField(rec, "role")
		recType := strField(rec, "type")
		if role == "" && recType != "" {
			if !cursorKnownTypes[recType] {
				ps.FmtUnknownCount++
				unknownSet[recType] = true
			}
			role = recType
		} else if role != "" && !cursorKnownRoles[role] {
			ps.FmtUnknownCount++
			unknownSet[role] = true
		}

		msg, _ := rec["message"].(map[string]any)
		var content any
		if msg != nil {
			content = msg["content"]
			if m := strField(msg, "model"); m != "" {
				currentModel = m
			}
		} else {
			content = rec["content"]
		}

		switch role {
		case "user":
			txt := strings.TrimSpace(extractTextBlocks(content))
			if txt != "" && !isToolResultContent(content) {
				ps.NPrompts++
				cumChars += len(txt)
				if firstPrompt == "" {
					firstPrompt = clipText(txt, 80)
				}
			}
		case "assistant":
			ps.NAssistant++
			txt := extractTextBlocks(content)
			for _, fp := range extractCursorEditedFiles(content, ps.Cwd) {
				editedSet[fp] = true
			}
			// Check for explicit usage first (Cursor headless / newer versions)
			usage, _ := rec["usage"].(map[string]any)
			if usage == nil && msg != nil {
				usage, _ = msg["usage"].(map[string]any)
			}
			if usage != nil && (intField(usage, "input_tokens") > 0 || intField(usage, "output_tokens") > 0) {
				hasExactTok = true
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
						Model:           currentModel,
						InputTokens:     inTok,
						OutputTokens:    outTok,
						CacheReadTokens: readTok,
						CacheWrite:      writeTok,
						ContextTokens:   ctxTok,
					})
				}
			} else if !hasExactTok {
				// Deterministic fallback estimate when local Cursor transcript omits token counts
				outTok := int(float64(len(txt)) / CharsPerToken)
				if outTok < 1 && len(trimmed) > 20 {
					outTok = int(float64(len(trimmed)) / (CharsPerToken * 2.0))
				}
				cumChars += len(txt) + 120 // include tool-call overhead
				ctxTok := int(float64(cumChars) / CharsPerToken)
				if ctxTok < 100 {
					ctxTok = 100
				}
				// Assume ~75% prefix cache reuse across turns after the first turn
				cacheRead := 0
				uncachedIn := ctxTok
				if len(ps.Turns) > 0 {
					cacheRead = int(float64(ctxTok) * 0.75)
					uncachedIn = ctxTok - cacheRead
				}
				ps.TokensIn += uncachedIn
				ps.TokensCacheRead += cacheRead
				ps.TokensOut += outTok
				ps.ContextTokens = ctxTok
				ps.Turns = append(ps.Turns, TurnUsage{
					Model:           currentModel,
					InputTokens:     uncachedIn,
					OutputTokens:    outTok,
					CacheReadTokens: cacheRead,
					ContextTokens:   ctxTok,
				})
			}
		case "result":
			if usage, ok := rec["usage"].(map[string]any); ok && usage != nil && !hasExactTok {
				inTok := intField(usage, "input_tokens")
				outTok := intField(usage, "output_tokens")
				readTok := intField(usage, "cache_read_input_tokens")
				if inTok > 0 || outTok > 0 {
					ps.TokensIn = inTok
					ps.TokensOut = outTok
					ps.TokensCacheRead = readTok
					if inTok+readTok > ps.ContextTokens {
						ps.ContextTokens = inTok + readTok
					}
				}
			}
		}
	}

	for _, t := range ps.Turns {
		ps.CostUSD += priceTurn(t)
	}
	if firstPrompt != "" {
		scrubbed, redactions := ScrubSecrets(firstPrompt)
		ps.Title = scrubbed
		ps.RedactionsCount += redactions
	} else {
		ps.Title = "(untitled Cursor session)"
	}
	if ps.LastActivityTS == "" {
		if !modTime.IsZero() {
			ps.LastActivityTS = modTime.UTC().Format(time.RFC3339)
		} else {
			ps.LastActivityTS = time.Now().UTC().Format(time.RFC3339)
		}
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

func extractCursorEditedFiles(content any, cwd string) []string {
	arr, ok := content.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range arr {
		b, ok := item.(map[string]any)
		if !ok || strField(b, "type") != "tool_use" {
			continue
		}
		if !cursorEditTools[strField(b, "name")] {
			continue
		}
		inp, _ := b["input"].(map[string]any)
		for _, k := range []string{"path", "file_path", "target_file", "target_notebook"} {
			if fp := strField(inp, k); fp != "" {
				if norm := normalizeRelPath(fp, cwd); norm != "" {
					out = append(out, norm)
				}
				break
			}
		}
	}
	return out
}

func decodeProjectSlug(slug string) string {
	s := strings.TrimSpace(slug)
	if s == "" {
		return "cursor-workspace"
	}
	// Slugs often look like "Users-alice-projects-my-app" or "-home-alice-code-api"
	for _, marker := range []string{"-solutions-", "-projects-", "-repos-", "-workspace-", "-workspaces-", "-code-", "-dev-", "-src-", "-git-"} {
		if idx := strings.Index(strings.ToLower(s), marker); idx >= 0 {
			rest := s[idx+len(marker):]
			if rest != "" {
				return rest
			}
		}
	}
	return strings.TrimLeft(s, "-")
}

func normalizeRelPath(fp, cwd string) string {
	fp = strings.ReplaceAll(strings.TrimSpace(fp), "\\", "/")
	if fp == "" {
		return ""
	}
	cwdNorm := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(cwd), "\\", "/"), "/")
	if cwdNorm != "" {
		if strings.HasPrefix(strings.ToLower(fp), strings.ToLower(cwdNorm)+"/") {
			fp = fp[len(cwdNorm)+1:]
		} else if rel, err := filepath.Rel(cwd, fp); err == nil && !strings.HasPrefix(rel, "..") {
			fp = strings.ReplaceAll(rel, "\\", "/")
		}
	}
	if isAbsAnyOS(fp) {
		_, rel := inferProjectAndRelPath(fp)
		if rel != "" {
			return rel
		}
		parts := strings.Split(strings.TrimRight(fp, "/"), "/")
		return parts[len(parts)-1]
	}
	return fp
}
