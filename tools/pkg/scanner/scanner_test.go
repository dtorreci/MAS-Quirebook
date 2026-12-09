package scanner

import (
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
