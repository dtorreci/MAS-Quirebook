// quirebook-push — Sovereign Micro-Emitter CLI for MAS-Quirebook
//
// Scans local coding-agent logs (Claude Code, Agy / Antigravity CLI, OpenAI Codex CLI,
// and Cursor) plus optional project instruction files (AGENTS.md / CLAUDE.md / GEMINI.md /
// MEMORY.md / .cursorrules / .cursor/rules/*.mdc), scrubs secrets deterministically on the
// user's own laptop, and pushes ONLY numeric/structural FinOps deltas to a MAS-Quirebook gateway.
//
// Raw transcripts NEVER leave the local machine.
package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dtorreci/MAS-Quirebook/tools/pkg/scanner"
)

var version = "1.0.0"

type ingestResponse struct {
	OK               bool   `json:"ok"`
	OwnerID          string `json:"owner_id"`
	SessionsAccepted int    `json:"sessions_accepted"`
	AuditsAccepted   int    `json:"audits_accepted"`
	PublishedToBindu int    `json:"published_to_bindu"`
	DashboardURL     string `json:"dashboard_url,omitempty"`
	Error            string `json:"error,omitempty"`
}

func main() {
	home, _ := os.UserHomeDir()
	defaultClaude := ""
	defaultAgy := ""
	defaultCodex := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	defaultCursor := ""
	if home != "" {
		defaultClaude = filepath.Join(home, ".claude")
		defaultAgy = filepath.Join(home, ".gemini", "antigravity-cli", "brain")
		if defaultCodex == "" {
			defaultCodex = filepath.Join(home, ".codex")
		}
		defaultCursor = filepath.Join(home, ".cursor")
	}

	gatewayURL := flag.String("gateway", strings.TrimSpace(os.Getenv("QUIREBOOK_GATEWAY_URL")), "MAS-Quirebook gateway base URL (e.g. https://quirebook.example.com) or env QUIREBOOK_GATEWAY_URL")
	token := flag.String("token", strings.TrimSpace(os.Getenv("QUIREBOOK_TOKEN")), "Personal owner Bearer token (or env QUIREBOOK_TOKEN)")
	claudeDir := flag.String("claude-dir", defaultClaude, "Path to local Claude Code directory (~/.claude)")
	agyDir := flag.String("agy-dir", defaultAgy, "Path to local Agy / Antigravity brain directory")
	codexDir := flag.String("codex-dir", defaultCodex, "Path to local OpenAI Codex CLI directory ($CODEX_HOME or ~/.codex)")
	cursorDir := flag.String("cursor-dir", defaultCursor, "Path to local Cursor directory (~/.cursor)")
	projectsDir := flag.String("projects-dir", "", "Optional root folder of git repos to audit fixed-context files (AGENTS.md, CLAUDE.md, GEMINI.md, MEMORY.md, .cursorrules)")
	machineID := flag.String("machine", "", "Logical machine label (defaults to sanitized hostname, or host-<hash> in --privacy-strict)")
	handoffAt := flag.Int("handoff-at", scanner.DefaultHandoffAt, "Context token threshold for counterfactual handoff simulation")
	sinceHours := flag.Int("since-hours", 0, "Only include sessions modified within the last N hours (0 = all)")
	defaultStrict := strings.EqualFold(strings.TrimSpace(os.Getenv("QUIREBOOK_PRIVACY_STRICT")), "1") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("QUIREBOOK_PRIVACY_STRICT")), "true")
	privacyStrict := flag.Bool("privacy-strict", defaultStrict, "Zero-text anonymous mode: reuse agent conversation hash as title, hash project names & hostname, omit git branches and edited file paths (or env QUIREBOOK_PRIVACY_STRICT=1)")
	dryRun := flag.Bool("dry-run", false, "Scan locally and print summary without sending anything over the network")
	printJSON := flag.Bool("print-json", false, "With --dry-run, print the exact JSON payload that would be uploaded")
	insecure := flag.Bool("insecure", false, "Skip TLS certificate verification (local dev only)")
	timeout := flag.Duration("timeout", 30*time.Second, "HTTP upload timeout")
	showVersion := flag.Bool("version", false, "Print quirebook-push version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("quirebook-push %s\n", version)
		return
	}

	var since time.Time
	if *sinceHours > 0 {
		since = time.Now().Add(-time.Duration(*sinceHours) * time.Hour)
	}

	start := time.Now()
	batch, sum, err := scanner.ScanWorkstation(scanner.ScanOptions{
		ClaudeDir:        *claudeDir,
		AgyDir:           *agyDir,
		CodexDir:         *codexDir,
		CursorDir:        *cursorDir,
		ProjectsDir:      *projectsDir,
		MachineID:        *machineID,
		HandoffThreshold: *handoffAt,
		Since:            since,
		PrivacyStrict:    *privacyStrict,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "scan failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("MAS-Quirebook Local Scan (%s)\n", time.Since(start).Round(time.Millisecond))
	fmt.Printf("  Machine:          %s\n", batch.MachineID)
	fmt.Printf("  Sessions found:   %d (Agy: %d, Claude Code: %d, Codex: %d, Cursor: %d)\n",
		sum.TotalSessions, sum.AgySessions, sum.ClaudeSessions, sum.CodexSessions, sum.CursorSessions)
	fmt.Printf("  Projects audited: %d\n", sum.ProjectsAudited)
	fmt.Printf("  Est. spend:       $%.2f  |  Counterfactual handoff savings: $%.2f\n", sum.TotalCostUSD, sum.TotalSavingsUSD)
	fmt.Printf("  Secrets scrubbed: %d  |  Format drift alerts: %d\n", sum.TotalRedactions, sum.FormatDriftCount)
	if *privacyStrict {
		fmt.Printf("  Privacy mode:     STRICT (0 prompt text, 0 repo/branch/file names, 0 hostname; agent conversation hash reused)\n")
	} else {
		fmt.Printf("  Privacy mode:     standard (0 raw transcripts; pass --privacy-strict to anonymize titles, repos, branches, files & hostname)\n")
	}

	if *dryRun {
		if *printJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(batch); err != nil {
				fmt.Fprintf(os.Stderr, "json encode error: %v\n", err)
				os.Exit(1)
			}
		} else {
			fmt.Println("\n[dry-run] No network request sent. Re-run with --print-json to inspect every byte, or omit --dry-run to push.")
		}
		return
	}

	if strings.TrimSpace(*gatewayURL) == "" {
		fmt.Fprintln(os.Stderr, "\nerror: --gateway (or QUIREBOOK_GATEWAY_URL) is required unless --dry-run is set")
		os.Exit(2)
	}
	if strings.TrimSpace(*token) == "" {
		fmt.Fprintln(os.Stderr, "\nerror: --token (or QUIREBOOK_TOKEN) is required unless --dry-run is set")
		os.Exit(2)
	}
	if len(batch.Sessions) == 0 && len(batch.Audits) == 0 {
		fmt.Println("\nNothing to upload (0 sessions and 0 project audits found).")
		return
	}

	payload, err := json.Marshal(batch)
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal failed: %v\n", err)
		os.Exit(1)
	}

	endpoint := strings.TrimRight(*gatewayURL, "/") + "/api/v1/ingest"
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintf(os.Stderr, "request build failed: %v\n", err)
		os.Exit(1)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(*token))
	req.Header.Set("User-Agent", "quirebook-push/"+version)

	httpClient := &http.Client{
		Timeout: *timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: *insecure, //nolint:gosec // explicit opt-in for local dev
			},
		},
	}

	fmt.Printf("\nUploading %d bytes to %s...\n", len(payload), endpoint)
	resp, err := httpClient.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "upload failed: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var res ingestResponse
	_ = json.Unmarshal(body, &res)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !res.OK {
		msg := res.Error
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		fmt.Fprintf(os.Stderr, "gateway rejected upload (HTTP %d): %s\n", resp.StatusCode, msg)
		os.Exit(1)
	}

	fmt.Printf("Upload OK!\n")
	fmt.Printf("  Owner:              %s\n", res.OwnerID)
	fmt.Printf("  Sessions accepted:  %d\n", res.SessionsAccepted)
	fmt.Printf("  Audits accepted:    %d\n", res.AuditsAccepted)
	fmt.Printf("  Published to Bindu: %d\n", res.PublishedToBindu)
	if res.DashboardURL != "" {
		fmt.Printf("  Your private board: %s\n", res.DashboardURL)
	}
}
