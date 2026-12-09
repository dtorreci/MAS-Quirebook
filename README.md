# MAS-Quirebook — Sovereign Coding-Agent Governance, Handoff & FinOps MAS

**Reinventing [`bitnash-labs/quirebook`](https://github.com/bitnash-labs/quirebook) as a vendor-agnostic, real-time, sovereign Multi-Agent System on Bindu Sovereign AI Fabric (`v0.52.520`).**

> **Status:** Architectural Release v1.0.0 — 100% offline-validated against `bindu-studio v0.52.520` (`message-types`, `cel-reactor` + 9 in-process dry-runs, `semantic-ai-reactor`, `dashboard`, `go test ./...`, `plugin doctor --strict`, and `solution validate --strict`).

---

## 1. Why Reinvent Quirebook on Bindu?

The original `quirebook` is an exemplary local-first Python tool for Claude Code sessions, but it hits structural ceilings when moving to **teams, heterogeneous coding agents, and real-time governance**:
- Coupled to a single vendor's undocumented `.jsonl` format and `claude -p` cloud summarization.
- Passive polling (30s UI refresh, 10m Git sync, HTTP polling across machines).
- State split across four mutable silos (`index.db`, `state.db`, config JSONs, and a Git branch using timestamp Last-Write-Wins).

**MAS-Quirebook** re-architects the domain around Bindu's **Event-Driven Horn Clause Contract ($P_1 \land P_2 \dots \rightarrow Q$)** and **Deterministic Sandwich (`Go BPR / CEL -> Sovereign Local AI -> CEL`)**:

- **Zero Loose Binaries (`bindu-quirebook-plugin`, pure-Go BPR Plugin):** Streams coding-agent JSONL logs (native **Claude Code** + **Agy / Antigravity CLI** parsers) skipping heavy blobs unread, tracks **schema drift** (`FormatDriftAlert`), simulates **counterfactual handoff savings & reread breakeven**, audits **fixed-context token tax** (`AGENTS.md`/`CLAUDE.md`/`GEMINI.md`/`MEMORY.md`), scrubs secrets deterministically (`[redacted]`, including Google AI Studio `AQ.` keys), and includes a unit-tested **Zero-Leak Fixture Anonymizer**.
- **Digital Twins over the Bindu Mesh (`retentionValue: 1`):** `AgentSessionTwin@1.0.0` (`$producer = session_id`), `ProjectContextAudit@1.0.0` (`$producer = project_id`), `SanitizedKnowledgeCard@1.0.0`, and `WorkCardTwin@1.0.0` (`$producer = card_id`) replace Git LWW merges with immutable ledger provenance and native mesh RBAC.
- **Zero-AI Sub-Millisecond Governance Gates (`poc_cel_reactor_config.json`):** 10 compiled Google CEL reactors covering **real-time multi-session file conflict detection**, **FinOps handoff advisories**, **schema drift alerts**, the **stricter-only sharing policy lattice** (`off < review < auto`), **human-in-the-loop Kanban proposals** (AI never mutates the board), **WIP limit checks**, and **delayed 14-day stale-session timers**.
- **Model-Agnostic Perceptual AI (`poc_semantic_reactor_config.json` + `poc_semantic_reactor_config.gemini.json`):** Summaries can be generated with **Google Gemini** (`gemini-3.5-flash-lite`), **local sovereign Ollama** (`qwen2.5-coder:0.5b`), or **any OpenAI-compatible LLM/SLM** (vLLM, LM Studio, OpenAI, Groq, OpenRouter, etc.) — just specify `api_endpoint`, `api_key_secret` (`secret:<VAULT_KEY>`), and `model_id`.
- **7 Native Bindu Console Dashboards (`poc_dashboards.json`):** Multi-Agent Sessions, FinOps & Counterfactual Savings, Fixed-Context Token Tax Audit, Live File Conflict Radar, Mesh WorkBoard Kanban, Federated Knowledge Cards, and Schema Drift Sentinel.
- **Reusable Patterns for `/solutions`:** Documented in [`docs/QUIREBOOK_PATTERNS_FOR_BINDU.md`](./docs/QUIREBOOK_PATTERNS_FOR_BINDU.md) with a live context-weight audit script [`scripts/audit_solutions_context.sh`](./scripts/audit_solutions_context.sh).

---

## 2. End-to-End Event DAG

```mermaid
flowchart TD
    subgraph Ingress["Local Edge Observation (Go BPR Plugin — Zero Raw Transcripts in Ledger)"]
        SCAN["AgentSessionScanRequest@1.0.0<br/>(persist: false) / 15m Cron"]
        EXTREQ["SessionTranscriptExtractRequest@1.0.0<br/>(persist: false)"]
        BPR["bindu-quirebook-plugin (Pure Go BPR)<br/>Stream Parser · Drift Counter · Handoff Bench<br/>Fixed-Context Auditor · Secret Scrubber"]
        DELTA["RawSessionDelta@1.0.0"]
        AUDIT["ProjectContextAudit@1.0.0<br/>(Digital Twin, retention=1)"]
        DIGEST["RawSessionTranscriptDigest@1.0.0<br/>(persist: false, scrubbed)"]
    end

    subgraph PreCEL["Zero-AI Deterministic CEL Gates (< 300 us)"]
        MAT["quirebook-session-twin-materializer<br/>Cache Ratio · Stricter-Only Lattice"]
        TWIN["AgentSessionTwin@1.0.0<br/>(Digital Twin, retention=1)"]
        CONF_R["quirebook-file-conflict-detector<br/>Zero-RAG Live Overlap Check"]
        CONF["FileConflictAlert@1.0.0"]
        HAND_R["quirebook-handoff-advisor<br/>Context >= 200k / Low Cache"]
        HAND["HandoffRecommendation@1.0.0"]
        DRIFT_R["quirebook-format-drift-watcher"]
        DRIFT["FormatDriftAlert@1.0.0"]
    end

    subgraph AI["Sovereign Local Perceptual AI (Ollama)"]
        SUM_AI["quirebook-session-summarizer<br/>Constrained Ground-Term Extractor"]
        VERD["SessionSummaryVerdict@1.0.0<br/>(local only)"]
    end

    subgraph PostCEL["Post-AI Governance, Kanban & Stale Timers (ZERO AI)"]
        KC_GATE["quirebook-knowledge-card-gate<br/>Policy Lattice + Cost Masking"]
        KC["SanitizedKnowledgeCard@1.0.0<br/>(pending_review | published)"]
        DEC["HandoffDecisionEvent@1.0.0<br/>(Human Review Approval)"]
        PUB["quirebook-card-publisher"]
        PROP_R["quirebook-board-proposal-gate"]
        PROP["WorkCardProposal@1.0.0"]
        CMD["WorkCardCommand@1.0.0<br/>(Human Board Action)"]
        WC_MAT["quirebook-workcard-materializer<br/>Zero-RAG WIP Guard"]
        WC["WorkCardTwin@1.0.0<br/>(Digital Twin, retention=1)"]
        STALE_S["quirebook-stale-session-scheduler"]
        SCH["SystemScheduledEvent -> SystemCronJob"]
        STALE_N["quirebook-stale-session-notifier"]
        STALE["StaleSessionReminder@1.0.0"]
    end

    subgraph Views["Bindu Console"]
        DASH["7 Native Dashboards<br/>Sessions · FinOps · Context Tax · Conflicts · Kanban · Cards · Drift"]
    end

    SCAN & EXTREQ --> BPR
    BPR --> DELTA & AUDIT & DIGEST
    DELTA --> MAT --> TWIN
    AUDIT -.->|"Zero-RAG Policy"| MAT
    DELTA --> CONF_R --> CONF
    TWIN -.->|"Zero-RAG 24h Peers"| CONF_R
    TWIN --> HAND_R --> HAND
    DELTA --> DRIFT_R --> DRIFT
    DIGEST --> SUM_AI --> VERD
    VERD --> KC_GATE --> KC
    TWIN -.->|"Zero-RAG Policy/Cost"| KC_GATE
    DEC --> PUB --> KC
    VERD --> PROP_R --> PROP
    CMD --> WC_MAT --> WC
    AUDIT -.->|"Zero-RAG WIP Limit"| WC_MAT
    TWIN --> STALE_S --> SCH --> STALE_N --> STALE
    TWIN & AUDIT & CONF & HAND & DRIFT & WC & KC -.-> DASH
```

---

## 3. Repository Artifact Inventory

| Bindu Level | File | Description |
| :--- | :--- | :--- |
| **Docs & Path B Patterns** | [`AGENTS.md`](./AGENTS.md), [`docs/QUIREBOOK_PATTERNS_FOR_BINDU.md`](./docs/QUIREBOOK_PATTERNS_FOR_BINDU.md), [`scripts/audit_solutions_context.sh`](./scripts/audit_solutions_context.sh) | Lean `< 650`-token agent adapter, 5 reusable Quirebook-to-Bindu patterns, and live fixed-context token tax audit across `~/solutions`. |
| **Level 0 — Schemas** | [`poc_message_types.json`](./poc_message_types.json) | 16 versioned MessageTypes (`persist: false` on transient inputs/digests; `retentionValue: 1` on Digital Twins). |
| **Level 2 — CEL Kinetics** | [`poc_cel_reactor_config.json`](./poc_cel_reactor_config.json) | 10 deterministic CEL reactors (Session Twin + Policy Lattice, File Conflict Radar, Handoff Advisor, Format Drift Watcher, Knowledge Card Gate, Card Publisher, Board Proposal Gate, WorkCard WIP Materializer, Stale Session Scheduler & Notifier). |
| **Level 2 — Perceptual AI** | [`poc_semantic_reactor_config.json`](./poc_semantic_reactor_config.json), [`poc_semantic_reactor_config.gemini.json`](./poc_semantic_reactor_config.gemini.json) | Constrained `quirebook-session-summarizer` for sovereign local Ollama (`qwen2.5-coder:0.5b`) or Google AI Studio (`gemini-3.5-flash-lite` via `secret:GEMINI_API_KEY`). |
| **Level 2 — Go BPR Plugin** | [`bindu-quirebook-plugin/`](./bindu-quirebook-plugin/README.md) | Pure-Go BPR plugin (`runtime: "bpr"`, zero third-party deps) with streaming parser, drift sentinel, counterfactual handoff bench, fixed-context auditor, secret scrubber, and zero-leak fixture anonymizer. |
| **Level 2 — Dashboards** | [`poc_dashboards.json`](./poc_dashboards.json) | 7 native Bindu Console dashboards. |
| **Level 3 — Manifest** | [`solution.json`](./solution.json) | Declarative `MASSolutionSet` manifest (`quirebook-agent-governance-mas@1.0.0`). |
| **Level 4 — Operations** | [`deploy_mas_solution.sh`](./deploy_mas_solution.sh) | Offline Preflight Validation Gate (`--dry-run`) and non-destructive merge rollout. |

---

## 4. Model-Agnostic Summarization (Gemini, Ollama, or Any Model)

`quirebook-session-summarizer` is **not tied to any single AI vendor**. You can run session summaries with **Google Gemini**, **local Ollama**, or **any OpenAI-compatible `/chat/completions` model** simply by specifying three fields in your Semantic AI Reactor config (`poc_semantic_reactor_config.json` or `poc_semantic_reactor_config.gemini.json`):

| Provider / Model | `api_endpoint` | `api_key_secret` | `model_id` |
| :--- | :--- | :--- | :--- |
| **Google Gemini (AI Studio)** *(live-verified)* | `https://generativelanguage.googleapis.com/v1beta/openai/chat/completions` | `secret:GEMINI_API_KEY` | `gemini-3.5-flash-lite` *(or any Gemini model)* |
| **Local Ollama (Edge / Air-Gapped)** *(default)* | `http://localhost:11434/v1/chat/completions` | `ollama-local` | `qwen2.5-coder:0.5b` *(or `llama3.2`, `mistral`, etc.)* |
| **Any OpenAI-Compatible Endpoint** *(vLLM, OpenAI, Groq, OpenRouter, LM Studio…)* | `https://<provider>/v1/chat/completions` | `secret:<YOUR_KEY_NAME>` | `<your-model-id>` |

> **Automatic Vault Secret Check:** Deploying with `./deploy_mas_solution.sh --with-gemini` checks `bindu-studio secrets list` during setup and prompts securely (or reads `$GEMINI_API_KEY`) to create `GEMINI_API_KEY` in the encrypted Bindu vault if missing.

---

## 5. Offline Validation, Context Audit & Deployment

```bash
# 1. Full offline Preflight Validation Gate (zero cluster mutation)
./deploy_mas_solution.sh --dry-run

# 2. Live Fixed-Context Token Tax Audit across ~/solutions
./scripts/audit_solutions_context.sh ~/solutions

# 3. Deploy to Bindu Root (local Ollama default, or --with-gemini for Google AI Studio)
./deploy_mas_solution.sh --with-gemini --auth <user:pass> --yes
```
