package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseCodexSessionAndDrift(t *testing.T) {
	jsonl := `{"timestamp":"2026-12-09T10:00:00Z","type":"session_meta","payload":{"id":"codex-7f3b2","cwd":"/home/alice/projects/billing-api","model":"gpt-5.2-codex","git":{"branch":"feat/invoices"}}}
{"timestamp":"2026-12-09T10:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>linux</environment_context>"}]}}
{"timestamp":"2026-12-09T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Fix invoice tax rounding with key sk-1234567890abcdefghijklmnop"}]}}
{"timestamp":"2026-12-09T10:00:05Z","type":"response_item","payload":{"type":"function_call","name":"apply_patch","arguments":"*** Begin Patch\n*** Update File: /home/alice/projects/billing-api/internal/tax.go\n*** Add File: internal/tax_test.go\n*** End Patch"}}
{"timestamp":"2026-12-09T10:00:06Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":50000,"cached_input_tokens":40000,"output_tokens":600,"reasoning_output_tokens":200}}}}
{"timestamp":"2026-12-09T10:01:00Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":220000,"cached_input_tokens":180000,"output_tokens":900}}}}
{"timestamp":"2026-12-09T10:01:10Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":235000,"cached_input_tokens":200000,"output_tokens":800}}}}
{"timestamp":"2026-12-09T10:01:20Z","type":"compacted","payload":{}}
{"timestamp":"2026-12-09T10:01:30Z","type":"future_codex_record","payload":{}}
`
	ps, err := ParseCodexSessionReader(strings.NewReader(jsonl), "fallback-id", DefaultHandoffAt)
	if err != nil {
		t.Fatalf("ParseCodexSessionReader failed: %v", err)
	}
	if ps.Provider != "codex" {
		t.Fatalf("expected provider=codex, got %q", ps.Provider)
	}
	if ps.SessionID != "codex-7f3b2" {
		t.Fatalf("expected session_id=codex-7f3b2, got %q", ps.SessionID)
	}
	if ps.ProjectName != "billing-api" || ps.GitBranch != "feat/invoices" {
		t.Fatalf("unexpected project/branch: %q / %q", ps.ProjectName, ps.GitBranch)
	}
	if ps.NPrompts != 1 {
		t.Fatalf("expected 1 human prompt (skipping <environment_context>), got %d", ps.NPrompts)
	}
	if strings.Contains(ps.Title, "sk-1234567890") || ps.RedactionsCount < 1 {
		t.Fatalf("secret not scrubbed in Codex title: %q (redactions=%d)", ps.Title, ps.RedactionsCount)
	}
	if ps.ContextTokens != 235000 {
		t.Fatalf("expected ContextTokens=235000, got %d", ps.ContextTokens)
	}
	if ps.TokensCacheRead != 420000 {
		t.Fatalf("expected TokensCacheRead=420000, got %d", ps.TokensCacheRead)
	}
	if ps.NCompactions != 1 {
		t.Fatalf("expected 1 compaction, got %d", ps.NCompactions)
	}
	if ps.FmtUnknownCount != 1 || len(ps.FmtUnknownTypes) != 1 || ps.FmtUnknownTypes[0] != "future_codex_record" {
		t.Fatalf("expected format drift for future_codex_record, got count=%d types=%v", ps.FmtUnknownCount, ps.FmtUnknownTypes)
	}
	if len(ps.FilesEdited) != 2 || ps.FilesEdited[0] != "internal/tax.go" || ps.FilesEdited[1] != "internal/tax_test.go" {
		t.Fatalf("expected edited files [internal/tax.go internal/tax_test.go], got %v", ps.FilesEdited)
	}
	if ps.CostUSD <= 0 {
		t.Fatalf("expected positive Codex cost, got %f", ps.CostUSD)
	}
}

func TestWindowsPathsCrossOSNormalization(t *testing.T) {
	codexWin := `{"timestamp":"2026-12-09T10:00:00Z","type":"session_meta","payload":{"id":"win-cdx-1","cwd":"C:\\Users\\Alice\\Projects\\Billing-API","model":"gpt-5.2-codex","git":{"branch":"main"}}}
{"timestamp":"2026-12-09T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Fix Windows path handling"}]}}
{"timestamp":"2026-12-09T10:00:05Z","type":"response_item","payload":{"type":"function_call","name":"apply_patch","arguments":"*** Begin Patch\n*** Update File: c:\\users\\alice\\projects\\billing-api\\cmd\\app.go\n*** Add File: D:\\External\\other\\util.go\n*** End Patch"}}
`
	ps, err := ParseCodexSessionReader(strings.NewReader(codexWin), "fb", DefaultHandoffAt)
	if err != nil {
		t.Fatalf("ParseCodexSessionReader (Windows) failed: %v", err)
	}
	if ps.ProjectName != "Billing-API" {
		t.Fatalf("expected project Billing-API, got %q", ps.ProjectName)
	}
	for _, f := range ps.FilesEdited {
		if strings.Contains(f, ":") || strings.Contains(f, "\\") || strings.Contains(strings.ToLower(f), "users/alice") {
			t.Fatalf("Windows drive/home path leaked into FilesEdited: %q", f)
		}
	}
	if len(ps.FilesEdited) != 2 || ps.FilesEdited[0] != "cmd/app.go" {
		t.Fatalf("unexpected Windows normalized edited files: %v", ps.FilesEdited)
	}
}

func TestParseCursorSessionAndRulesAudit(t *testing.T) {
	jsonl := `{"role":"user","message":{"content":[{"type":"text","text":"Refactor login handler and strip token=SuperSecret99"}]}}
{"role":"assistant","message":{"content":[{"type":"text","text":"Updating src/auth/login.ts now."},{"type":"tool_use","name":"StrReplace","input":{"path":"src/auth/login.ts"}},{"type":"tool_use","name":"Write","input":{"file_path":"src/auth/login.test.ts"}}]}}
{"role":"assistant","message":{"content":[{"type":"text","text":"Tests pass."}]}}
`
	mt := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	ps, err := ParseCursorSessionReader(strings.NewReader(jsonl), "cur-abc-123", "Users-alice-projects-web-portal", mt, DefaultHandoffAt)
	if err != nil {
		t.Fatalf("ParseCursorSessionReader failed: %v", err)
	}
	if ps.Provider != "cursor" {
		t.Fatalf("expected provider=cursor, got %q", ps.Provider)
	}
	if ps.ProjectName != "web-portal" {
		t.Fatalf("expected decoded project web-portal, got %q", ps.ProjectName)
	}
	if ps.NPrompts != 1 || ps.NAssistant != 2 {
		t.Fatalf("expected 1 prompt / 2 assistant turns, got %d / %d", ps.NPrompts, ps.NAssistant)
	}
	if strings.Contains(ps.Title, "SuperSecret99") || ps.RedactionsCount < 1 {
		t.Fatalf("secret leaked in Cursor title: %q", ps.Title)
	}
	if len(ps.FilesEdited) != 2 || ps.FilesEdited[0] != "src/auth/login.test.ts" || ps.FilesEdited[1] != "src/auth/login.ts" {
		t.Fatalf("expected edited files from Cursor tools, got %v", ps.FilesEdited)
	}
	if ps.ContextTokens <= 0 || ps.CostUSD <= 0 {
		t.Fatalf("expected deterministic token/cost estimate for Cursor, got ctx=%d cost=%f", ps.ContextTokens, ps.CostUSD)
	}
}

func TestScanWorkstationAllFourProvidersAndStrictPrivacy(t *testing.T) {
	tmp := t.TempDir()

	// Project with .cursorrules + .cursor/rules/style.mdc
	proj := filepath.Join(tmp, "projects", "omni-app")
	if err := os.MkdirAll(filepath.Join(proj, ".cursor", "rules"), 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(proj, ".cursorrules"), []byte(strings.Repeat("rule ", 100)), 0644)
	_ = os.WriteFile(filepath.Join(proj, ".cursor", "rules", "style.mdc"), []byte(strings.Repeat("mdc ", 100)), 0644)

	// Codex rollout
	codexDir := filepath.Join(tmp, "codex", "sessions", "2026", "12", "09")
	_ = os.MkdirAll(codexDir, 0755)
	_ = os.WriteFile(filepath.Join(codexDir, "rollout-2026-12-09T10-00-00-cdx1.jsonl"), []byte(
		`{"timestamp":"2026-12-09T10:00:00Z","type":"session_meta","payload":{"id":"cdx-1","cwd":"/home/alice/projects/omni-app","model":"gpt-5.2-codex","git":{"branch":"secret-branch"}}}`+"\n"+
			`{"timestamp":"2026-12-09T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Confidential roadmap prompt"}]}}`+"\n"+
			`{"timestamp":"2026-12-09T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":12000,"cached_input_tokens":8000,"output_tokens":400}}}}`+"\n",
	), 0644)

	// Cursor transcript
	cursorDir := filepath.Join(tmp, "cursor", "projects", "Users-alice-projects-omni-app", "agent-transcripts", "cur-1")
	_ = os.MkdirAll(cursorDir, 0755)
	_ = os.WriteFile(filepath.Join(cursorDir, "cur-1.jsonl"), []byte(
		`{"role":"user","message":{"content":[{"type":"text","text":"Secret customer feature"}]}}`+"\n"+
			`{"role":"assistant","message":{"content":[{"type":"text","text":"Done."},{"type":"tool_use","name":"Write","input":{"path":"secret.ts"}}]}}`+"\n",
	), 0644)

	batch, sum, err := ScanWorkstation(ScanOptions{
		CodexDir:      filepath.Join(tmp, "codex"),
		CursorDir:     filepath.Join(tmp, "cursor"),
		ProjectsDir:   filepath.Join(tmp, "projects"),
		PrivacyStrict: true,
	})
	if err != nil {
		t.Fatalf("ScanWorkstation failed: %v", err)
	}
	if sum.TotalSessions != 2 || sum.CodexSessions != 1 || sum.CursorSessions != 1 {
		t.Fatalf("expected 1 codex + 1 cursor session, got %+v", sum)
	}
	if sum.ProjectsAudited != 1 {
		t.Fatalf("expected 1 audited project, got %d", sum.ProjectsAudited)
	}
	filesAudited := strField(batch.Audits[0], "files_audited_csv")
	if !strings.Contains(filesAudited, ".cursorrules") || !strings.Contains(filesAudited, ".cursor/rules/style.mdc") {
		t.Fatalf("expected cursor rules audited, got %q", filesAudited)
	}
	// Verify PrivacyStrict stripped prompts, branches, repo names, and files
	for _, s := range batch.Sessions {
		if strings.Contains(strField(s, "title"), "Confidential") || strings.Contains(strField(s, "title"), "Secret") {
			t.Fatalf("strict privacy leaked title: %v", s["title"])
		}
		if strField(s, "git_branch") != "" || strField(s, "files_edited_csv") != "" {
			t.Fatalf("strict privacy leaked branch/files: %v / %v", s["git_branch"], s["files_edited_csv"])
		}
		if strings.Contains(strField(s, "project_name"), "omni-app") {
			t.Fatalf("strict privacy leaked project_name: %v", s["project_name"])
		}
	}
}
