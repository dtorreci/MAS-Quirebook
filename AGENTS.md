# AGENTS.md — MAS-Quirebook Sovereign Agent Governance MAS

Lean AI adapter (`< 650 tokens` fixed context budget) for **MAS-Quirebook** (`quirebook-agent-governance-mas`) on **Bindu Sovereign AI Fabric (`v0.52.520`)**.

See [`README.md`](./README.md) and [`docs/QUIREBOOK_PATTERNS_FOR_BINDU.md`](./docs/QUIREBOOK_PATTERNS_FOR_BINDU.md) for full architecture, event DAG, and reusable Bindu patterns.

## Mandatory Guardrails

1. **Official Bindu Tooling Only:** Never touch `~/.bindu/**/runtime/data/bindu_messages.db` directly. Use `bindu-studio query` or `/api/v1/messages/sql`.
2. **Zero Raw Transcripts in Ledger:** `SessionTranscriptExtractRequest` and `RawSessionTranscriptDigest` MUST remain `persist: false`. Only secret-scrubbed digests enter local Ollama inference; only `SanitizedKnowledgeCard` federates across the mesh.
3. **Deterministic Sandwich (`BPR/CEL -> Local AI -> CEL`):**
   - `bindu-quirebook-plugin` (Go BPR) handles streaming JSONL parsing, schema-drift counting, counterfactual handoff math, fixed-context auditing, and regex secret scrubbing.
   - `quirebook-session-summarizer` (local Ollama) emits `SessionSummaryVerdict` only — never mutates `WorkCardTwin` or publishes cards directly.
   - Post-AI CEL gates enforce the **stricter-only policy lattice** (`off < review < auto`), cost masking, Kanban proposals (`WorkCardProposal`), and per-person WIP checks.
4. **Validation-First Rollout:** Every edit must pass `./deploy_mas_solution.sh --dry-run` (exit code `0`) and deploy non-destructively via `* merge --yes`.
