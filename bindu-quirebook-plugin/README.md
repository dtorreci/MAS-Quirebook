# bindu-quirebook-plugin (Go BPR Plugin)

Native Bindu BPR plugin (`runtime: "bpr"`, zero standalone binaries, zero third-party Go dependencies) powering **MAS-Quirebook**:

1. **`OnEvent("AgentSessionScanRequest")` / `OnTrigger("scheduled-scan")`**:
   - Streams coding-agent session logs (Claude Code `~/.claude/projects/*/*.jsonl` and Agy/Antigravity `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`), skipping heavy blobs unread (`api-request-blob`, `file-history-snapshot`, `attachment`).
   - Tracks **schema format drift** (`fmt_records`, `fmt_unknown_count`, `fmt_broken_count`, `fmt_unknown_types_csv`) without ever aborting parsing.
   - Runs **counterfactual handoff savings simulation** (`estimated_handoff_savings_usd`, `reread_breakeven_tokens`) directly from per-turn token usage.
   - Audits **fixed-context weight** (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `MEMORY.md`) across repositories in `solutions_dir` (e.g., `~/solutions`) and emits `ProjectContextAudit@1.0.0`.
2. **`OnEvent("SessionTranscriptExtractRequest")`**:
   - Reads a local session transcript, deterministically scrubs secrets (`[redacted]`), compacts to budget (`<= 12,000 chars`), and emits `RawSessionTranscriptDigest@1.0.0` (`persist: false`) for local Ollama summarization.
3. **Zero-Leak Fixture Anonymizer (`AnonymizeSessionJSONL`)**:
   - Included and unit-tested (`go test ./...`) so maintainers can capture anonymized regression fixtures whenever `FormatDriftAlert` triggers.
