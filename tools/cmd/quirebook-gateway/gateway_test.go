package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dtorreci/MAS-Quirebook/tools/pkg/scanner"
)

type mockBackend struct {
	published []map[string]any
	lastSQLs  []string
	rows      []map[string]any
}

func (m *mockBackend) PublishBatch(envelopes []map[string]any) (int, error) {
	m.published = append(m.published, envelopes...)
	return len(envelopes), nil
}

func (m *mockBackend) QuerySQL(sql string) ([]map[string]any, error) {
	m.lastSQLs = append(m.lastSQLs, sql)
	return m.rows, nil
}

func TestGatewayAntiSpoofingAndOwnerIsolation(t *testing.T) {
	aliceToken := "qb_alice_supersecret_token_123456"
	bobToken := "qb_bob_anothersecret_token_987654"

	tmp := t.TempDir()
	ownersPath := filepath.Join(tmp, "owners.json")
	cfg := map[string]any{
		"owners": []map[string]any{
			{"owner_id": "alice", "display_name": "Alice", "token_sha256": HashToken(aliceToken)},
			{"owner_id": "bob", "display_name": "Bob", "token_sha256": HashToken(bobToken)},
		},
	}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(ownersPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := LoadOwnerStore(ownersPath)
	if err != nil {
		t.Fatalf("LoadOwnerStore failed: %v", err)
	}

	mock := &mockBackend{}
	gw := &GatewayServer{
		Store:        store,
		Backend:      mock,
		BinduUser:    "quirebook-gw",
		PublicURL:    "https://quirebook.example.com",
		SecureCookie: false,
	}
	ts := httptest.NewServer(gw.Handler())
	defer ts.Close()

	// 1. Alice tries to SPOOF Bob's author_id and project_id in the ingest payload
	spoofBatch := scanner.IngestBatch{
		SchemaVersion: "1.0.0",
		MachineID:     "alice-mac",
		Audits: []map[string]any{
			{
				"project_id":           "my-api",
				"project_name":         "my-api",
				"fixed_context_bytes":  3500,
				"fixed_context_tokens": 1000,
			},
		},
		Sessions: []map[string]any{
			{
				"session_id":       "bob:sess-001",
				"provider":         "antigravity",
				"project_id":       "bob:my-api",
				"project_name":     "my-api",
				"author_id":        "bob",
				"author_name":      "Bob",
				"title":            "Deploy with key sk-1234567890abcdefghijklmnop",
				"n_prompts":        3,
				"n_assistant":      4,
				"tokens_in":        1000,
				"tokens_out":       500,
				"context_tokens":   210000,
				"cost_usd":         1.25,
				"last_activity_ts": "2026-12-09T12:00:00Z",
				"fmt_records":      10,
			},
		},
	}
	body, _ := json.Marshal(spoofBatch)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/ingest", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	if len(mock.published) != 2 {
		t.Fatalf("expected 2 published envelopes (1 audit + 1 session), got %d", len(mock.published))
	}

	// Verify Audit was forcibly stamped to Alice
	auditEnv := mock.published[0]
	if auditEnv["$group"] != "quirebook-alice" {
		t.Fatalf("expected $group=quirebook-alice, got %v", auditEnv["$group"])
	}
	auditFields := auditEnv["fields"].(map[string]any)
	if auditFields["project_id"] != "alice:my-api" {
		t.Fatalf("expected project_id=alice:my-api, got %v", auditFields["project_id"])
	}

	// Verify Session was forcibly stamped to Alice (spoofed Bob stripped!) and secret scrubbed
	sessEnv := mock.published[1]
	if sessEnv["$group"] != "quirebook-alice" {
		t.Fatalf("expected $group=quirebook-alice, got %v", sessEnv["$group"])
	}
	sessFields := sessEnv["fields"].(map[string]any)
	if sessFields["author_id"] != "alice" || sessFields["author_name"] != "Alice" {
		t.Fatalf("spoofing succeeded! got author_id=%v author_name=%v", sessFields["author_id"], sessFields["author_name"])
	}
	if sessFields["session_id"] != "alice:sess-001" {
		t.Fatalf("expected session_id=alice:sess-001, got %v", sessFields["session_id"])
	}
	if sessFields["project_id"] != "alice:my-api" {
		t.Fatalf("expected project_id=alice:my-api, got %v", sessFields["project_id"])
	}
	if strings.Contains(sessFields["title"].(string), "sk-1234567890") {
		t.Fatalf("secret leaked in title: %v", sessFields["title"])
	}

	// 2. Verify Bob's dashboard SQL queries ONLY filter for Bob and NEVER reference Alice
	reqDash, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/dashboard", nil)
	reqDash.Header.Set("Authorization", "Bearer "+bobToken)
	respDash, err := http.DefaultClient.Do(reqDash)
	if err != nil {
		t.Fatal(err)
	}
	if respDash.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for Bob dashboard, got %d", respDash.StatusCode)
	}
	respDash.Body.Close()

	if len(mock.lastSQLs) != 6 {
		t.Fatalf("expected 6 scoped SQL queries, got %d", len(mock.lastSQLs))
	}
	for i, q := range mock.lastSQLs {
		if strings.Contains(q, "alice") {
			t.Fatalf("query #%d leaked alice scope: %s", i, q)
		}
		if !strings.Contains(q, "bob") {
			t.Fatalf("query #%d missing bob scope filter: %s", i, q)
		}
		if strings.Contains(strings.ToUpper(q), "REPLACE(") || strings.Contains(strings.ToLower(q), "printf(") {
			t.Fatalf("query #%d uses banned Bindu SQL function: %s", i, q)
		}
	}

	// 3. Verify unauthenticated request is rejected with 401
	reqUnauth, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/dashboard", nil)
	respUnauth, err := http.DefaultClient.Do(reqUnauth)
	if err != nil {
		t.Fatal(err)
	}
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", respUnauth.StatusCode)
	}
	respUnauth.Body.Close()
}

func TestGatewayAccessAuditLogging(t *testing.T) {
	aliceToken := "qb_alice_supersecret_token_123456"
	aliceHash := HashToken(aliceToken)
	badToken := "qb_wrong_token_9999999999"

	tmp := t.TempDir()
	ownersPath := filepath.Join(tmp, "owners.json")
	cfg := map[string]any{
		"owners": []map[string]any{
			{"owner_id": "alice", "display_name": "Alice", "token_sha256": aliceHash},
		},
	}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(ownersPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := LoadOwnerStore(ownersPath)
	if err != nil {
		t.Fatalf("LoadOwnerStore failed: %v", err)
	}

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	gw := &GatewayServer{
		Store:        store,
		Backend:      &mockBackend{},
		BinduUser:    "quirebook-gw",
		PublicURL:    "https://quirebook.example.com",
		SecureCookie: false,
	}
	ts := httptest.NewServer(gw.Handler())
	defer ts.Close()

	// 0. Verify log sanitization strips CRLF / control chars directly
	if got := sanitizeLogVal("Mozilla/5.0\r\nFAKE LOG\t!", 96); got != "Mozilla/5.0  FAKE LOG !" {
		t.Fatalf("sanitizeLogVal unexpected result: %q", got)
	}

	// 1. Failed login with CF headers
	reqFail, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/login", strings.NewReader(`{"token":"`+badToken+`"}`))
	reqFail.Header.Set("CF-Connecting-IP", "203.0.113.42")
	reqFail.Header.Set("CF-IPCountry", "ES")
	reqFail.Header.Set("User-Agent", "Mozilla/5.0 TestAgent")
	respFail, err := http.DefaultClient.Do(reqFail)
	if err != nil {
		t.Fatal(err)
	}
	respFail.Body.Close()
	if respFail.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", respFail.StatusCode)
	}

	// 2. Successful login
	reqOK, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/login", strings.NewReader(`{"token":"`+aliceToken+`"}`))
	reqOK.Header.Set("CF-Connecting-IP", "203.0.113.42")
	reqOK.Header.Set("CF-IPCountry", "ES")
	reqOK.Header.Set("User-Agent", "TestBrowser/1.0")
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	cookies := respOK.Cookies()
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK || len(cookies) == 0 {
		t.Fatalf("expected 200 + cookie, got %d cookies=%d", respOK.StatusCode, len(cookies))
	}

	// 3. Portal visit with cookie
	reqPortal, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	reqPortal.AddCookie(cookies[0])
	reqPortal.Header.Set("CF-Connecting-IP", "203.0.113.42")
	reqPortal.Header.Set("CF-IPCountry", "ES")
	respPortal, err := http.DefaultClient.Do(reqPortal)
	if err != nil {
		t.Fatal(err)
	}
	respPortal.Body.Close()

	// 4. Dashboard fetch with cookie
	reqDash, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/dashboard", nil)
	reqDash.AddCookie(cookies[0])
	reqDash.Header.Set("CF-Connecting-IP", "203.0.113.42")
	reqDash.Header.Set("CF-IPCountry", "ES")
	respDash, err := http.DefaultClient.Do(reqDash)
	if err != nil {
		t.Fatal(err)
	}
	respDash.Body.Close()

	// 5. Logout with cookie
	reqOut, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/logout", nil)
	reqOut.AddCookie(cookies[0])
	reqOut.Header.Set("CF-Connecting-IP", "203.0.113.42")
	respOut, err := http.DefaultClient.Do(reqOut)
	if err != nil {
		t.Fatal(err)
	}
	respOut.Body.Close()

	logs := logBuf.String()
	for _, want := range []string{
		"[auth] login failed ip=203.0.113.42 country=ES",
		"[auth] login ok owner=alice ip=203.0.113.42 country=ES",
		"[portal] visit owner=alice ip=203.0.113.42 country=ES",
		"[dashboard] ok owner=alice ip=203.0.113.42 country=ES",
		"[auth] logout owner=alice ip=203.0.113.42",
	} {
		if !strings.Contains(logs, want) {
			t.Fatalf("expected audit log containing %q, got:\n%s", want, logs)
		}
	}
	for _, forbidden := range []string{aliceToken, aliceHash, badToken, "\r\nFAKE LOG"} {
		if strings.Contains(logs, forbidden) {
			t.Fatalf("audit log leaked forbidden string %q:\n%s", forbidden, logs)
		}
	}
}
