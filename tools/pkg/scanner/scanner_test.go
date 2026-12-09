package scanner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScrubSecretsInTitle(t *testing.T) {
	jsonl := `{"type":"USER_INPUT","created_at":"2026-12-09T10:00:00Z","content":"<USER_REQUEST>Use key AQ.Ab8RN6ABCDEFGHIJKLMNOPQRSTUVWXYZ12345678901234567890 and token=mySuperSecret123</USER_REQUEST>"}
{"type":"PLANNER_RESPONSE","created_at":"2026-12-09T10:00:05Z","model":"gemini-3-pro","input_tokens":1000,"cache_read_tokens":9000,"output_tokens":200,"tool_calls":[{"name":"edit_file","args":{"Path":"\"/Users/alice/projects/payments-api/cmd/server.go\""}}]}
`
	ps, err := ParseAgySessionReader(strings.NewReader(jsonl), "agy-secret-01", DefaultHandoffAt)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(ps.Title, "AQ.Ab8RN6") || strings.Contains(ps.Title, "mySuperSecret123") {
		t.Fatalf("secret leaked into title: %q", ps.Title)
	}
	if ps.RedactionsCount < 2 {
		t.Fatalf("expected >= 2 redactions, got %d", ps.RedactionsCount)
	}
	if ps.ProjectName != "payments-api" {
		t.Fatalf("expected project payments-api, got %q", ps.ProjectName)
	}
	if len(ps.FilesEdited) != 1 || ps.FilesEdited[0] != "cmd/server.go" {
		t.Fatalf("expected [cmd/server.go], got %v", ps.FilesEdited)
	}
}

func TestScanWorkstationBothProvidersAndAudit(t *testing.T) {
	tmp := t.TempDir()

	// Create mock projects dir
	proj := filepath.Join(tmp, "projects", "demo-service")
	if err := os.MkdirAll(proj, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "AGENTS.md"), []byte(strings.Repeat("rule ", 200)), 0644); err != nil {
		t.Fatal(err)
	}

	// Create mock Agy session
	agyLogDir := filepath.Join(tmp, "agy", "sess-agy-1", ".system_generated", "logs")
	if err := os.MkdirAll(agyLogDir, 0755); err != nil {
		t.Fatal(err)
	}
	agyData := `{"type":"USER_INPUT","created_at":"2026-12-09T11:00:00Z","content":"<USER_REQUEST>Refactor auth middleware</USER_REQUEST>"}
{"type":"PLANNER_RESPONSE","created_at":"2026-12-09T11:01:00Z","model":"gemini-3-pro","input_tokens":5000,"cache_read_tokens":205000,"output_tokens":400,"tool_calls":[{"name":"write_file","args":{"Path":"\"/home/alice/projects/demo-service/auth.go\""}}]}
`
	if err := os.WriteFile(filepath.Join(agyLogDir, "transcript.jsonl"), []byte(agyData), 0644); err != nil {
		t.Fatal(err)
	}

	// Create mock Claude Code session
	claudeProjDir := filepath.Join(tmp, "claude", "projects", "-home-alice-projects-demo-service")
	if err := os.MkdirAll(claudeProjDir, 0755); err != nil {
		t.Fatal(err)
	}
	claudeData := `{"type":"user","cwd":"/home/alice/projects/demo-service","gitBranch":"feat/auth","timestamp":"2026-12-09T11:05:00Z","message":{"role":"user","content":"Add unit tests"}}
{"type":"assistant","timestamp":"2026-12-09T11:05:10Z","message":{"id":"msg_1","model":"claude-sonnet-4-5","usage":{"input_tokens":800,"output_tokens":300,"cache_read_input_tokens":50000,"cache_creation_input_tokens":2000},"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/home/alice/projects/demo-service/auth_test.go"}}]}}
`
	if err := os.WriteFile(filepath.Join(claudeProjDir, "sess-claude-1.jsonl"), []byte(claudeData), 0644); err != nil {
		t.Fatal(err)
	}

	batch, sum, err := ScanWorkstation(ScanOptions{
		ClaudeDir:   filepath.Join(tmp, "claude"),
		AgyDir:      filepath.Join(tmp, "agy"),
		ProjectsDir: filepath.Join(tmp, "projects"),
		MachineID:   "alice-laptop",
	})
	if err != nil {
		t.Fatalf("ScanWorkstation failed: %v", err)
	}
	if sum.TotalSessions != 2 || sum.AgySessions != 1 || sum.ClaudeSessions != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if sum.ProjectsAudited != 1 || len(batch.Audits) != 1 {
		t.Fatalf("expected 1 project audit, got %d", len(batch.Audits))
	}
	if len(batch.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(batch.Sessions))
	}
}

func TestScanWorkstationPrivacyStrictMode(t *testing.T) {
	tmp := t.TempDir()

	// Create mock confidential client project dir
	proj := filepath.Join(tmp, "projects", "acme-bank-payroll")
	if err := os.MkdirAll(proj, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "CLAUDE.md"), []byte(strings.Repeat("rule ", 200)), 0644); err != nil {
		t.Fatal(err)
	}

	// Agy session with real UUID conversation ID
	agyUUID := "cb7a279a-a3d5-4157-924e-346530295b10"
	agyLogDir := filepath.Join(tmp, "agy", agyUUID, ".system_generated", "logs")
	if err := os.MkdirAll(agyLogDir, 0755); err != nil {
		t.Fatal(err)
	}
	agyData := `{"type":"USER_INPUT","created_at":"2026-12-09T11:00:00Z","content":"<USER_REQUEST>Migrate Maria Lopez payroll ledger for Acme Bank</USER_REQUEST>"}
{"type":"PLANNER_RESPONSE","created_at":"2026-12-09T11:01:00Z","model":"gemini-3-pro","input_tokens":5000,"cache_read_tokens":205000,"output_tokens":400,"tool_calls":[{"name":"write_file","args":{"Path":"\"/home/alice/projects/acme-bank-payroll/internal/salaries.go\""}}]}
`
	if err := os.WriteFile(filepath.Join(agyLogDir, "transcript.jsonl"), []byte(agyData), 0644); err != nil {
		t.Fatal(err)
	}

	// Claude Code session with non-UUID name + custom title + confidential git branch
	claudeProjDir := filepath.Join(tmp, "claude", "projects", "-home-alice-projects-acme-bank-payroll")
	if err := os.MkdirAll(claudeProjDir, 0755); err != nil {
		t.Fatal(err)
	}
	claudeData := `{"type":"custom-title","customTitle":"Fix Acme Bank SSN export"}
{"type":"user","cwd":"/home/alice/projects/acme-bank-payroll","gitBranch":"feat/acme-confidential-q4","timestamp":"2026-12-09T11:05:00Z","message":{"role":"user","content":"Check Juan Perez tax record"}}
{"type":"assistant","timestamp":"2026-12-09T11:05:10Z","message":{"id":"msg_1","model":"claude-sonnet-4-5","usage":{"input_tokens":800,"output_tokens":300,"cache_read_input_tokens":50000,"cache_creation_input_tokens":2000},"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/home/alice/projects/acme-bank-payroll/tax/export.go"}}]}}
`
	if err := os.WriteFile(filepath.Join(claudeProjDir, "human-named-session.jsonl"), []byte(claudeData), 0644); err != nil {
		t.Fatal(err)
	}

	batch, _, err := ScanWorkstation(ScanOptions{
		ClaudeDir:     filepath.Join(tmp, "claude"),
		AgyDir:        filepath.Join(tmp, "agy"),
		ProjectsDir:   filepath.Join(tmp, "projects"),
		PrivacyStrict: true,
	})
	if err != nil {
		t.Fatalf("ScanWorkstation strict failed: %v", err)
	}
	if !strings.HasPrefix(batch.MachineID, "host-") {
		t.Fatalf("expected anonymized host-<hash> machine_id, got %q", batch.MachineID)
	}
	if len(batch.Audits) != 1 || len(batch.Sessions) != 2 {
		t.Fatalf("expected 1 audit and 2 sessions, got audits=%d sessions=%d", len(batch.Audits), len(batch.Sessions))
	}

	auditProj := batch.Audits[0]["project_id"].(string)
	if !strings.HasPrefix(auditProj, "proj-") {
		t.Fatalf("expected proj-<hash> in audit, got %q", auditProj)
	}

	foundAgyUUID := false
	for _, s := range batch.Sessions {
		if s["project_id"].(string) != auditProj || s["project_name"].(string) != auditProj {
			t.Fatalf("session project %v/%v did not match anonymized audit project %q", s["project_id"], s["project_name"], auditProj)
		}
		if s["git_branch"].(string) != "" {
			t.Fatalf("git_branch should be empty in strict mode, got %q", s["git_branch"])
		}
		if s["files_edited_csv"].(string) != "" {
			t.Fatalf("files_edited_csv should be empty in strict mode, got %q", s["files_edited_csv"])
		}
		if s["session_id"].(string) == agyUUID {
			foundAgyUUID = true
			if s["title"].(string) != "conv:"+agyUUID {
				t.Fatalf("expected Agy UUID reused as title, got %q", s["title"])
			}
		} else {
			if !strings.HasPrefix(s["title"].(string), "conv-") {
				t.Fatalf("expected non-UUID session ID hashed in title, got %q", s["title"])
			}
		}
	}
	if !foundAgyUUID {
		t.Fatalf("expected Agy conversation UUID %q to be preserved", agyUUID)
	}

	rawJSON, _ := json.Marshal(batch)
	payload := strings.ToLower(string(rawJSON))
	for _, leaked := range []string{
		"acme", "payroll", "maria", "lopez", "juan", "perez", "ssn",
		"salaries.go", "export.go", "confidential", "human-named-session",
	} {
		if strings.Contains(payload, leaked) {
			t.Fatalf("strict privacy payload leaked %q:\n%s", leaked, string(rawJSON))
		}
	}
}

func TestSimulateHandoffHighInitialContextNoRunaway(t *testing.T) {
	// Regression test: resumed sessions starting >= 200k tokens must not trigger
	// a fake handoff on every single turn and produce absurd negative savings (e.g. -$42 on $7 spend).
	turns := make([]TurnUsage, 0, 30)
	for i := 0; i < 30; i++ {
		ctx := 240000 + i*7000
		turns = append(turns, TurnUsage{
			Model:           "gemini-3-pro",
			InputTokens:     5000,
			OutputTokens:    500,
			CacheReadTokens: ctx - 5000,
			ContextTokens:   ctx,
		})
	}
	sim := SimulateHandoff(turns, DefaultHandoffPrompt, DefaultHandoffAt)
	if sim.Handoffs > 3 {
		t.Fatalf("runaway handoffs detected: got %d handoffs across 30 turns (expected <= 3)", sim.Handoffs)
	}
	if sim.SavingsUSD <= 0 {
		t.Fatalf("expected positive savings for 30-turn 240k->443k session, got $%.4f (actual=$%.4f, counter=$%.4f)",
			sim.SavingsUSD, sim.ActualCostUSD, sim.CounterfactualCostUSD)
	}
}
