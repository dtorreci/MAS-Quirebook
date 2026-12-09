package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScrubSecrets(t *testing.T) {
	raw := "Using key " + "sk-ant-api03-" + "1234567890abcdefghijklmno and token " + "ghp_" + "1234567890abcdefghijklmnopqrstuvwxyz and password=SuperSecret99!"
	scrubbed, count := ScrubSecrets(raw)
	if count != 3 {
		t.Fatalf("expected 3 redactions, got %d (output: %s)", count, scrubbed)
	}
	for _, leaked := range []string{"sk-ant-" + "api03", "ghp_" + "1234567890", "SuperSecret99!"} {
		if strings.Contains(scrubbed, leaked) {
			t.Fatalf("secret %q leaked into scrubbed output: %s", leaked, scrubbed)
		}
	}
}

func TestParseSessionAndFormatDriftSentinel(t *testing.T) {
	sample := strings.Join([]string{
		`{"type":"api-request-blob","huge":"should-be-skipped-unread"}`,
		`{"type":"user","cwd":"/home/dev/MAS-Quirebook","gitBranch":"main","timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":"Implement CEL conflict detector"}}`,
		`{"type":"assistant","timestamp":"2026-12-09T10:01:00Z","message":{"id":"msg_1","model":"claude-sonnet-4-5","content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/home/dev/MAS-Quirebook/poc_cel_reactor_config.json"}}],"usage":{"input_tokens":1000,"output_tokens":500,"cache_read_input_tokens":180000,"cache_creation_input_tokens":40000}}}`,
		`{"type":"assistant","timestamp":"2026-12-09T10:05:00Z","message":{"id":"msg_2","model":"claude-sonnet-4-5","content":[{"type":"text","text":"Done"}],"usage":{"input_tokens":1000,"output_tokens":400,"cache_read_input_tokens":0,"cache_creation_input_tokens":230000}}}`,
		`{"type":"future-v9-telemetry","foo":"bar"}`,
		`{not valid json at all`,
	}, "\n")

	ps, err := ParseClaudeSessionReader(strings.NewReader(sample), "sess-001", "-home-dev-MAS-Quirebook", 200000)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if ps.NPrompts != 1 || ps.NAssistant != 2 {
		t.Fatalf("expected 1 prompt and 2 assistant turns, got %d / %d", ps.NPrompts, ps.NAssistant)
	}
	if ps.FmtUnknownCount != 1 || len(ps.FmtUnknownTypes) != 1 || ps.FmtUnknownTypes[0] != "future-v9-telemetry" {
		t.Fatalf("expected format drift detection of future-v9-telemetry, got count=%d types=%v", ps.FmtUnknownCount, ps.FmtUnknownTypes)
	}
	if ps.FmtBrokenCount != 1 {
		t.Fatalf("expected 1 broken line, got %d", ps.FmtBrokenCount)
	}
	if len(ps.FilesEdited) != 1 || ps.FilesEdited[0] != "poc_cel_reactor_config.json" {
		t.Fatalf("expected relative edited file poc_cel_reactor_config.json, got %v", ps.FilesEdited)
	}
}

func TestCounterfactualHandoffSimulation(t *testing.T) {
	turns := []TurnUsage{
		{Model: "claude-sonnet-4-5", InputTokens: 500, OutputTokens: 300, CacheReadTokens: 15000, CacheWrite: 5000, ContextTokens: 20500},
		{Model: "claude-sonnet-4-5", InputTokens: 500, OutputTokens: 400, CacheReadTokens: 195000, CacheWrite: 15000, ContextTokens: 210500},
		// After a pause, cache expired and entire 215k context was rewritten
		{Model: "claude-sonnet-4-5", InputTokens: 500, OutputTokens: 400, CacheReadTokens: 0, CacheWrite: 215000, ContextTokens: 215500},
		{Model: "claude-sonnet-4-5", InputTokens: 500, OutputTokens: 400, CacheReadTokens: 220000, CacheWrite: 5000, ContextTokens: 225500},
	}
	sim := SimulateHandoff(turns, 3000, 200000)
	if sim.Handoffs != 1 {
		t.Fatalf("expected 1 counterfactual handoff, got %d", sim.Handoffs)
	}
	if sim.SavingsUSD <= 0 {
		t.Fatalf("expected positive savings after cache rewrite pause, got %+v", sim)
	}
	if sim.RereadBreakevenTokens <= 0 {
		t.Fatalf("expected positive reread breakeven tokens, got %+v", sim)
	}
}

func TestZeroLeakFixtureAnonymizer(t *testing.T) {
	raw := `{"type":"user","cwd":"/home/alice/secret-factory-erp","timestamp":"2026-12-09T12:00:00Z","message":{"role":"user","content":"Deploy secret-factory-erp with password=TopSecretClientPassword123"}}`
	anon, err := AnonymizeSessionJSONL(raw)
	if err != nil {
		t.Fatalf("anonymizer failed: %v", err)
	}
	for _, forbidden := range []string{"alice", "secret-factory-erp", "TopSecretClientPassword123"} {
		if strings.Contains(anon, forbidden) {
			t.Fatalf("sensitive string %q leaked into anonymized fixture: %s", forbidden, anon)
		}
	}
	if !strings.Contains(anon, `"type":"user"`) {
		t.Fatalf("structural key type was not preserved: %s", anon)
	}
}

func TestAuditSolutionsDir(t *testing.T) {
	tmp := t.TempDir()
	heavyProj := filepath.Join(tmp, "heavy-solution")
	leanProj := filepath.Join(tmp, "lean-solution")
	_ = os.MkdirAll(heavyProj, 0o755)
	_ = os.MkdirAll(leanProj, 0o755)

	_ = os.WriteFile(filepath.Join(heavyProj, "AGENTS.md"), []byte(strings.Repeat("x", 10000)), 0o644)
	_ = os.WriteFile(filepath.Join(leanProj, "AGENTS.md"), []byte(strings.Repeat("y", 1000)), 0o644)

	audits, err := AuditSolutionsDir(tmp)
	if err != nil {
		t.Fatalf("AuditSolutionsDir error: %v", err)
	}
	if len(audits) != 2 {
		t.Fatalf("expected 2 audited projects, got %d", len(audits))
	}
	for _, a := range audits {
		switch a["project_id"] {
		case "heavy-solution":
			if a["heavy_context_warning"] != true {
				t.Fatalf("expected heavy_context_warning=true for heavy-solution: %+v", a)
			}
		case "lean-solution":
			if a["heavy_context_warning"] != false {
				t.Fatalf("expected heavy_context_warning=false for lean-solution: %+v", a)
			}
		}
	}
}

func TestParseAgySessionAndDrift(t *testing.T) {
	sample := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-09T14:30:17Z","content":"<USER_REQUEST>\nConstruye MAS-Quirebook en Bindu\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-09T14:31:00Z","model":"gemini-4-neon-high","input_tokens":6000,"cache_read_tokens":12000,"output_tokens":950,"tool_calls":[{"name":"write_file","args":{"Path":"\"/workspace/solutions/MAS-Quirebook/poc_cel_reactor_config.json\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-09T14:31:05Z","content":"Created file."}`,
		`{"step_index":3,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","created_at":"2026-12-09T14:31:06Z"}`,
		`{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-09T14:31:07Z"}`,
		`{"step_index":5,"source":"MODEL","type":"FUTURE_AGY_EVENT","status":"DONE","created_at":"2026-12-09T14:31:08Z"}`,
	}, "\n")

	ps, err := ParseAgySessionReader(strings.NewReader(sample), "agy-conv-001", 200000)
	if err != nil {
		t.Fatalf("unexpected Agy parse error: %v", err)
	}
	if ps.Provider != "antigravity" {
		t.Fatalf("expected provider=antigravity, got %s", ps.Provider)
	}
	if ps.ProjectID != "mas-quirebook" || ps.ProjectName != "MAS-Quirebook" {
		t.Fatalf("expected inferred project MAS-Quirebook, got %s (%s)", ps.ProjectName, ps.ProjectID)
	}
	if ps.NPrompts != 1 || ps.NAssistant != 1 || ps.NCompactions != 1 {
		t.Fatalf("expected 1 prompt, 1 assistant turn, 1 checkpoint, got %d/%d/%d", ps.NPrompts, ps.NAssistant, ps.NCompactions)
	}
	if ps.TokensCacheRead != 12000 || ps.TokensIn != 6000 || ps.ContextTokens != 18000 {
		t.Fatalf("unexpected Agy token breakdown: in=%d read=%d ctx=%d", ps.TokensIn, ps.TokensCacheRead, ps.ContextTokens)
	}
	if len(ps.FilesEdited) != 1 || ps.FilesEdited[0] != "poc_cel_reactor_config.json" {
		t.Fatalf("expected relative edited file poc_cel_reactor_config.json, got %v", ps.FilesEdited)
	}
	if ps.FmtUnknownCount != 1 || ps.FmtUnknownTypes[0] != "FUTURE_AGY_EVENT" {
		t.Fatalf("expected schema drift detection for FUTURE_AGY_EVENT, got count=%d types=%v", ps.FmtUnknownCount, ps.FmtUnknownTypes)
	}
}

func TestParseCodexAndCursorInPlugin(t *testing.T) {
	codexJSONL := `{"timestamp":"2026-12-09T10:00:00Z","type":"session_meta","payload":{"id":"codex-01","cwd":"/home/dev/solutions/demo","model":"gpt-5.2-codex","git":{"branch":"main"}}}
{"timestamp":"2026-12-09T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Add Codex support"}]}}
{"timestamp":"2026-12-09T10:00:04Z","type":"response_item","payload":{"type":"function_call","name":"apply_patch","arguments":"*** Begin Patch\n*** Update File: main.go\n*** End Patch"}}
{"timestamp":"2026-12-09T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":20000,"cached_input_tokens":15000,"output_tokens":500}}}}
`
	cps, err := ParseCodexSessionReader(strings.NewReader(codexJSONL), "fb", defaultHandoffAt)
	if err != nil {
		t.Fatalf("ParseCodexSessionReader failed: %v", err)
	}
	if cps.Provider != "codex" || cps.SessionID != "codex-01" || cps.ContextTokens != 20000 || len(cps.FilesEdited) != 1 {
		t.Fatalf("unexpected codex parse: %+v", cps)
	}

	cursorJSONL := `{"role":"user","message":{"content":[{"type":"text","text":"Add Cursor support"}]}}
{"role":"assistant","message":{"content":[{"type":"text","text":"Editing file"},{"type":"tool_use","name":"StrReplace","input":{"path":"app.ts"}}]}}
`
	cur, err := ParseCursorSessionReader(strings.NewReader(cursorJSONL), "cur-01", "Users-dev-projects-demo", time.Now(), defaultHandoffAt)
	if err != nil {
		t.Fatalf("ParseCursorSessionReader failed: %v", err)
	}
	if cur.Provider != "cursor" || cur.ProjectName != "demo" || len(cur.FilesEdited) != 1 || cur.FilesEdited[0] != "app.ts" {
		t.Fatalf("unexpected cursor parse: %+v", cur)
	}
}

// Optional live read-only diagnostic over local ~/.gemini/antigravity-cli/brain sessions.
// Run with: QUIREBOOK_LIVE_AGY_REPORT=1 go test -v -run TestLiveAgySessionsReport ./...
func TestLiveAgySessionsReport(t *testing.T) {
	if os.Getenv("QUIREBOOK_LIVE_AGY_REPORT") != "1" {
		t.Skip("set QUIREBOOK_LIVE_AGY_REPORT=1 to print live Agy sessions report")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain")
	entries, err := os.ReadDir(agyDir)
	if err != nil {
		t.Fatalf("cannot read %s: %v", agyDir, err)
	}
	var (
		totalSessions, over200k, totalUnknown, totalBroken int
		totalIn, totalRead, totalOut                       int
		totalCost, totalSavings                            float64
	)
	type row struct {
		id, proj, title string
		ctx             int
		cachePct        float64
		cost, savings   float64
		breakeven       int
	}
	var top []row
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		tp := filepath.Join(agyDir, e.Name(), ".system_generated", "logs", "transcript.jsonl")
		if _, err := os.Stat(tp); err != nil {
			continue
		}
		ps, err := ParseAgySessionFile(tp, e.Name(), defaultHandoffAt)
		if err != nil {
			continue
		}
		totalSessions++
		totalIn += ps.TokensIn
		totalRead += ps.TokensCacheRead
		totalOut += ps.TokensOut
		totalCost += ps.CostUSD
		totalUnknown += ps.FmtUnknownCount
		totalBroken += ps.FmtBrokenCount
		if ps.EstimatedSavingsUSD > 0 {
			totalSavings += ps.EstimatedSavingsUSD
		}
		peakCtx := ps.ContextTokens
		for _, turn := range ps.Turns {
			if turn.ContextTokens > peakCtx {
				peakCtx = turn.ContextTokens
			}
		}
		if peakCtx >= defaultHandoffAt {
			over200k++
			tot := float64(ps.TokensIn + ps.TokensCacheRead)
			cp := 0.0
			if tot > 0 {
				cp = float64(ps.TokensCacheRead) / tot * 100.0
			}
			top = append(top, row{
				id: e.Name()[:8], proj: ps.ProjectName, title: clipText(ps.Title, 44),
				ctx: peakCtx, cachePct: cp, cost: ps.CostUSD,
				savings: ps.EstimatedSavingsUSD, breakeven: ps.RereadBreakevenTokens,
			})
		}
	}
	overallCache := 0.0
	if totalIn+totalRead > 0 {
		overallCache = float64(totalRead) / float64(totalIn+totalRead) * 100.0
	}
	t.Logf("AGY SUMMARY: sessions=%d | over_200k=%d | cache_hit=%.1f%% | est_spend=$%.2f | counterfactual_handoff_savings=$%.2f | drift_unknown=%d | broken=%d",
		totalSessions, over200k, overallCache, totalCost, totalSavings, totalUnknown, totalBroken)
	for i, r := range top {
		if i >= 10 {
			break
		}
		t.Logf("  [%s] proj=%-22s peak_ctx=%7d cache=%5.1f%% est=$%6.2f save=$%5.2f reread_be=%7d | %s",
			r.id, r.proj, r.ctx, r.cachePct, r.cost, r.savings, r.breakeven, r.title)
	}
}


