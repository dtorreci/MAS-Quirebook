# MAS-Quirebook — Live Cost, Conflict & Handoff Control for Coding Agents

Thank you for taking a look at **MAS-Quirebook** — a vendor-agnostic, real-time Multi-Agent System inspired by [`bitnash-labs/quirebook`](https://github.com/bitnash-labs/quirebook) and built on **Bindu (`v0.52.520`)**.

When working with terminal and IDE coding assistants such as **Claude Code**, **Antigravity (Agy)**, **OpenAI Codex CLI**, or **Cursor**, work naturally spreads across dozens of sessions: context windows grow past 200k tokens, cache misses add hidden cost, and parallel sessions can accidentally edit the same file. **MAS-Quirebook** observes your local coding sessions automatically, calculates what starting a fresh session (*handoff*) would save, flags concurrent file edits in real time, measures the per-turn token weight of your `AGENTS.md`/`CLAUDE.md`/`.cursorrules` files, summarizes sessions using **any AI model** (Google Gemini, local Ollama, etc.), and gives your team live dashboards and a shared Kanban board — **without ever storing or sharing raw chat transcripts**.

![Multi-Agent Sessions & Handoff Radar](docs/img/01-today-sessions.svg)

> **Status:** Release v1.0.0 — live-verified on `bindu-studio v0.52.520` (47 real Agy sessions + 12 repositories scanned in 0.32s, live Gemini 3.5 Flash Lite summarization verified, and 100% offline preflight validation passing).

---

## 1. Why Rebuild Quirebook on Bindu?

The original [`quirebook`](https://github.com/bitnash-labs/quirebook) is a thoughtful, well-crafted local-first Python tool for Claude Code, and this project gratefully builds on its ideas (local sovereignty, zero SaaS lock-in, and keeping AI strictly as a helper). Implementing the same domain on **Bindu** explores how those ideas scale when moving beyond a single developer and a single agent:

1. **Works across multiple coding agents:** Not locked to Claude Code's `.jsonl` format or Anthropic's `claude -p`. Reads **Claude Code** (`~/.claude`), **Agy / Antigravity** (`~/.gemini/antigravity-cli/brain`), **OpenAI Codex CLI** (`~/.codex/sessions/**/rollout-*.jsonl`), and **Cursor** (`~/.cursor/projects/*/agent-transcripts/*/*.jsonl`) side by side, while letting **any model** (Google Gemini, local Ollama, vLLM, OpenAI…) write the summaries.
2. **Real-time events instead of polling & Git sync:** Replaces 30-second UI polling, 10-minute Git branch sync loops, and four separate local stores (`index.db`, `state.db`, JSON configs, and a Git branch) with a single immutable event ledger and reactive rules (`< 300 µs`).
3. **AI kept strictly bounded:** Deterministic code handles parsing, secret redaction, cost math, conflict detection, sharing privacy rules, and Kanban WIP limits. The AI model **only** extracts a structured JSON summary from an already-redacted transcript — it never decides workflow or mutates board state.

---

## 2. Key Concepts & Terminology

This repository uses several concepts specific to the Bindu ecosystem and coding-agent FinOps. Thank you for bearing with the specialized vocabulary — here is a concise reference to make the architecture easy to follow:

| Term | Meaning in this project |
| :--- | :--- |
| **Bindu** | An edge-native, sovereign Multi-Agent System (MAS) platform built to run on your own hardware without cloud lock-in or per-event tolls. It orchestrates real-time event streams by combining strict deterministic logic, optional AI models, and an immutable event ledger governed by versioned semantic contracts. |
| **BPR Plugin (`Bindu Plugin Runtime`)** | A certified, native compiled Go plugin managed by Bindu as an isolated OS subprocess (full process and memory isolation). It handles tasks outside declarative rules — local filesystem or hardware I/O, streaming JSONL parsing, secret redaction, and heavy compute — while emitting schema-validated events onto the Bindu bus. |
| **CEL Reactor** | An in-process, sandboxed `if → then` rule written in Google CEL (no AI, runs in microseconds inside Bindu's Go core) that validates, computes, filters, or emits the next event. |
| **Semantic AI Reactor** | A schema-constrained LLM call (Gemini, Ollama, or any OpenAI-compatible model) whose sole responsibility is extracting structured facts into a validated JSON message — never controlling flow or mutating master state. |
| **Digital Twin (`retention=1`)** | The latest authoritative state of a single entity (one coding session, one repository, or one Kanban card), partitioned in the ledger by its unique `$producer` ID. |
| **Zero-RAG SQL** | Querying recent operational state directly via read-only SQL against Bindu's local event ledger (`v_messages`) — deterministic, sub-millisecond, and with no vector-database overhead. |
| **Handoff & Counterfactual Savings** | Starting a fresh session with a compact summary instead of carrying 200k+ tokens forward. The plugin replays your actual per-turn token history to estimate what cutting at 200k *would have* saved — and how many tokens the new session can re-read before breaking even. |
| **Fixed-Context Token Tax** | The baseline tokens sent on *every single turn* by always-loaded instruction files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `MEMORY.md`). |
| **Stricter-Only Policy Lattice** | Your team defines a sharing rule (`off`, `review`, or `auto`), and any developer can choose to be *more* private locally (`off` or `review`), never less private than the team baseline. |
| **Schema Drift Sentinel** | Because upstream coding tools evolve their undocumented log formats over time, the parser never crashes on unrecognized records — it counts unknown/broken lines and emits a `FormatDriftAlert`. |

---

## 3. How Events Flow (End-to-End DAG)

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

    subgraph AI["Model-Agnostic Perceptual AI (Gemini / Ollama / Any LLM)"]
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

### 3.1 The Bindu Deterministic Sandwich (`Deterministic → AI → Deterministic`)

Notice that the event graph above is **not** an LLM-orchestrated chain where a model decides what to call next. Every single decision boundary in **MAS-Quirebook** follows Bindu's **Deterministic Sandwich** architecture:

| Sandwich Layer | Engine in `MAS-Quirebook` | What it owns | What it NEVER does |
| :--- | :--- | :--- | :--- |
| **1. Top Bread (Pre-AI Deterministic Gate)** | Go BPR Plugin (`bindu-quirebook-plugin`) + Pre-AI CEL Reactors (`< 300 µs`, **zero tokens**) | Streaming JSONL parsing, schema-drift counting (`FormatDriftAlert`), counterfactual handoff FinOps math (`SimulateHandoff`), fixed-context weight audits, live multi-session file conflict detection (`FileConflictAlert`), and regex secret scrubbing (`[redacted]`) into a transient (`persist: false`) digest. | Never sends raw secrets, never wastes LLM tokens on math, dedup, or noise filtering. |
| **2. Filling (Constrained Perceptual AI)** | `AISemanticReactor` (`quirebook-session-summarizer` — Gemini, Ollama, or any model) | Pure **Ground-Term Extraction**: turns a scrubbed, compacted transcript into a strict JSON-schema `SessionSummaryVerdict` (`title`, `goal`, `summary`, `status`, `outcome`, `next_steps_csv`, `open_questions_csv`, `topics_csv`). | **Zero control flow.** Never routes messages, never publishes cards, never creates/moves Kanban items, never touches system state. |
| **3. Bottom Bread (Post-AI Deterministic Gate)** | Post-AI CEL Reactors (`quirebook-knowledge-card-gate`, `quirebook-card-publisher`, `quirebook-board-proposal-gate`, `quirebook-workcard-materializer`, `quirebook-stale-session-*`) | Enforces valid enums, applies the **stricter-only sharing policy lattice** (`off < review < auto`), masks USD costs (`show_costs`), gates publication behind human `HandoffDecisionEvent` approval, emits human-reviewable `WorkCardProposal` items, enforces per-person WIP limits on `WorkCardTwin`, and schedules 14-day stale-session timers. | Never lets probabilistic model output bypass governance, privacy, or human-in-the-loop boundaries. |

> [!IMPORTANT]
> **Control flow must live outside the model.**
>
> *"In the end, maintaining flat event contracts and deterministic per-event rules is usually much easier for a team to operate than maintaining complex topologies, yet the core principle remains the same: **control flow must live outside the model**."*

Because every transition is a flat, typed Horn Clause ($P_1 \land P_2 \dots \rightarrow Q$) over versioned schemas, any team member can test a single CEL rule in microseconds (`bindu-studio cel-reactor dry-run`), swap `gemini-3.5-flash-lite` for local Ollama without touching a single governance rule, and audit every decision directly in the immutable Bindu ledger — where every call in every direction (ingress, plugin emissions, CEL reactions, AI verdicts, and human approvals) is recorded and strictly bound to the semantic contract.

---

## 4. Repository Artifact Inventory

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

## 5. Model-Agnostic Summarization (Gemini, Ollama, or Any Model)

`quirebook-session-summarizer` is **not tied to any single AI vendor**. You can run session summaries with **Google Gemini**, **local Ollama**, or **any OpenAI-compatible `/chat/completions` model** simply by specifying three fields in your Semantic AI Reactor config (`poc_semantic_reactor_config.json` or `poc_semantic_reactor_config.gemini.json`):

| Provider / Model | `api_endpoint` | `api_key_secret` | `model_id` |
| :--- | :--- | :--- | :--- |
| **Google Gemini (AI Studio)** *(live-verified)* | `https://generativelanguage.googleapis.com/v1beta/openai/chat/completions` | `secret:GEMINI_API_KEY` | `gemini-3.5-flash-lite` *(or any Gemini model)* |
| **Local Ollama (Edge / Air-Gapped)** *(default)* | `http://localhost:11434/v1/chat/completions` | `ollama-local` | `qwen2.5-coder:0.5b` *(or `llama3.2`, `mistral`, etc.)* |
| **Any OpenAI-Compatible Endpoint** *(vLLM, OpenAI, Groq, OpenRouter, LM Studio…)* | `https://<provider>/v1/chat/completions` | `secret:<YOUR_KEY_NAME>` | `<your-model-id>` |

> **Automatic Vault Secret Check:** Deploying with `./deploy_mas_solution.sh --with-gemini` checks `bindu-studio secrets list` during setup and prompts securely (or reads `$GEMINI_API_KEY`) to create `GEMINI_API_KEY` in the encrypted Bindu vault if missing.

---

## 6. Offline Validation, Context Audit & Deployment

```bash
# 1. Full offline Preflight Validation Gate (zero cluster mutation)
./deploy_mas_solution.sh --dry-run

# 2. Live Fixed-Context Token Tax Audit across ~/solutions
./scripts/audit_solutions_context.sh ~/solutions

# 3. Deploy to Bindu Root (local Ollama default, or --with-gemini for Google AI Studio)
./deploy_mas_solution.sh --with-gemini --auth <user:pass> --yes
```

---

## 7. Bindu Console Dashboards Gallery & Column Reference

All 7 dashboards are declaratively defined in [`poc_dashboards.json`](./poc_dashboards.json) with self-documenting column headers. Below is each dashboard preview (rendered from real verified Agy + `~/solutions` + Gemini / CEL outputs) together with its **column-by-column hint guide**.

---

### 7.1 Multi-Agent Sessions & Handoff Radar (`quirebook-today-sessions`)

![Multi-Agent Sessions & Handoff Radar](docs/img/01-today-sessions.svg)

| Column | What it means & how to read it |
| :--- | :--- |
| **Last Seen (UTC)** | Timestamp of the most recent update persisted for this `AgentSessionTwin`. |
| **Agent Provider** | Coding agent engine (`antigravity`, `claude_code`, `gemini_cli`, `codex`, `ollama_agent`). |
| **Project** | Repository inferred automatically from edited file paths (e.g., `/solutions/<repo>/...`) or Git root. |
| **Session Title** | Custom session title, AI summary title, or first 80 characters of the first human prompt. |
| **Status** | Current lifecycle state (`in_progress`, `blocked`, `completed`, `abandoned`, `exploratory`). |
| **Live** | `1` if the agent session was active in the last 5 minutes (or has a live PID); `0` otherwise. |
| **Context Tokens** | Active context window size on the last turn (`input_tokens + cache_read_tokens`). **≥ 200.000** triggers a handoff advisory. |
| **Cache Hit %** | Share of input tokens served from prompt cache. **> 70 %** is healthy; lower values indicate cache expiration or prompt churn. |
| **Est. Spend (USD)** | Equivalent API spend estimated from per-turn model usage (formatted in `es_ES` locale: `,` decimal, `.` thousands). |
| **Handoff Savings** | Counterfactual USD savings if the session had been handed off past 200k tokens. Negative values mean cutting right before finishing would have cost more than continuing. |
| **Handoff Advised** | `1` when deterministic FinOps thresholds recommend starting a clean handoff session; `0` when safe to continue. |
| **Share Policy** | Effective sharing policy resolved by the **stricter-only lattice** (`off < review < auto`) combining team rules and local overrides. |

---

### 7.2 Spend & Counterfactual Handoff Savings by Project (`quirebook-finops-by-project`)

![Spend & Counterfactual Handoff Savings by Project](docs/img/02-finops-by-project.svg)

| Column | What it means & how to read it |
| :--- | :--- |
| **Project Repository** | Aggregated repository name across all sessions and providers. |
| **Total Spend (USD equiv.)** | Sum of estimated USD spend across the latest snapshot of each session in that repository. |
| **Handoff Savings Potential (USD)** | Sum of positive counterfactual handoff savings (`> 0`) if sessions exceeding 200k tokens had been split cleanly. |

---

### 7.3 Fixed Context Token Tax Audit (`quirebook-fixed-context-audit`)

![Fixed Context Token Tax Audit](docs/img/03-fixed-context-audit.svg)

| Column | What it means & how to read it |
| :--- | :--- |
| **Project Repository** | Directory audited under `~/solutions`. |
| **Fixed Tokens / Turn** | Estimated tokens (`bytes / 3.5`) of always-loaded instruction files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `MEMORY.md`) sent on **every single turn**. Target: **≤ 2.500 tokens**. |
| **Total Bytes** | Combined byte size of all detected fixed-context files in the repository. |
| **Heavy Warning** | `1` when `Fixed Tokens / Turn > 2.500` (recommended action: move long reference docs out of `AGENTS.md` into `docs/`). |
| **Team Share Policy** | Project-level sharing baseline (`off`, `review`, `auto`) read from `.quirebook/project.json` (defaults to `review`). |
| **Audited Context Files** | Exact instruction files counted in this repository. |

---

### 7.4 Real-Time Multi-Session File Conflict Radar (`quirebook-conflict-radar`)

![Real-Time Multi-Session File Conflict Radar](docs/img/04-conflict-radar.svg)

| Column | What it means & how to read it |
| :--- | :--- |
| **Detected At (UTC)** | Moment the CEL reactor detected overlapping edits (`< 300 µs`, zero AI). |
| **Project** | Repository where the collision occurred. |
| **Severity** | `high` when **both** sessions are live simultaneously; `medium` when both edited the same file within 24 hours. |
| **Triggering Session** | Session whose latest edit triggered the collision check. |
| **Conflicting Peer Session(s)** | Other active session ID(s) touching the same relative file(s). |
| **Overlapping Files** | Relative paths modified by `Edit`/`Write` in multiple sessions. *(An empty table in production means zero active collisions.)* |
| **Actionable Collision Advisory** | Deterministic guidance to coordinate or isolate a Git worktree before merging. |

---

### 7.5 Mesh WorkBoard Kanban & WIP Guard (`quirebook-workboard-kanban`)

![Mesh WorkBoard Kanban & WIP Guard](docs/img/05-workboard-kanban.svg)

| Column | What it means & how to read it |
| :--- | :--- |
| **Project** | Target project identifier. |
| **Column** | Current Kanban lane (`blocked`, `doing`, `todo`, `backlog`, `done`). |
| **Work Card Title** | Human-created or human-accepted work item (AI emits `WorkCardProposal`, never mutates the board directly). |
| **Assignee** | Operator who claimed the card (`WorkCardCommand` action `claim`). |
| **Assignee Doing Count** | Total non-deleted cards currently in `doing` for that assignee. |
| **WIP Limit / Person** | Maximum concurrent `doing` cards configured for the project (default `3`, `0` = unlimited). |
| **WIP Exceeded** | `1` when claiming or moving this card exceeds the per-person WIP limit (warning flag, never silently drops work). |
| **Last Updated By / Updated At** | Immutable ledger provenance of who performed the last state transition and when. |

---

### 7.6 Federated Sanitized Knowledge Cards (`quirebook-knowledge-cards`)

![Federated Sanitized Knowledge Cards](docs/img/06-knowledge-cards.svg)

| Column | What it means & how to read it |
| :--- | :--- |
| **Updated At (UTC)** | Last update timestamp of the `SanitizedKnowledgeCard` Digital Twin. |
| **Project / Agent Provider** | Project ID and coding agent (`antigravity`, `claude_code`, etc.). |
| **Author** | Operator display name (never raw email or system home path). |
| **Publish Gate** | `pending_review` (waiting for human `HandoffDecisionEvent` approval under `review` policy) or `published`. |
| **Session Outcome Status** | Validated enum (`completed`, `in_progress`, `blocked`, `abandoned`, `exploratory`). |
| **Sanitized Title / Key Outcome** | Structured engineering summary produced by Gemini/Ollama from a secret-scrubbed transient digest (`persist: false`). Never contains raw transcripts. |
| **Open Next Steps** | Remaining tasks that also feed `WorkCardProposal` and clean handoff prompts. |
| **Cost** | Session USD spend if `show_costs = true` on the project, otherwise **`oculto`** (masked by deterministic CEL policy). |

---

### 7.7 Schema Drift Sentinel & Format Health (`quirebook-format-health`)

![Schema Drift Sentinel & Format Health](docs/img/07-format-health.svg)

| Column | What it means & how to read it |
| :--- | :--- |
| **Alerted At (UTC)** | Timestamp when upstream agent log schema drift was detected. |
| **Agent Provider** | Provider whose JSONL format changed (`antigravity`, `claude_code`, etc.). |
| **Severity** | `warning` if new unknown record types appeared; `critical` if broken/malformed lines occurred or unknown ratio > 15 %. |
| **Affected Session** | Session ID where drift was observed. |
| **Records Parsed** | Total JSONL lines parsed in that session. |
| **Unknown Types** | Count of unrecognized record types skipped without aborting (`0` = healthy). |
| **Broken Lines** | Count of unreadable JSON lines skipped (`0` = healthy). |
| **New Unrecognized Types** | Exact new `type` strings observed so maintainers can capture an anonymized fixture and update `bindu-quirebook-plugin`. |
| **Maintainer Guidance** | Actionable diagnostic next step. *(An empty table in production means 100 % healthy parsing with zero schema drift.)* |

---

## 8. Sharing Your Bindu Instance Safely — Owner-Isolated Portal & Micro-Emitter CLI

Want to let a collaborator or friend analyze their own **Claude Code** or **Antigravity (Agy)** sessions using your hosted `bindu-root` — **without** asking them to install Bindu, **without** sharing your Bindu credentials, and **without** exposing your own sessions or any other Bindu solutions on the same host?

The standalone, zero-dependency Go module under [`tools/`](tools/) provides two lightweight binaries designed specifically for safe multi-owner sharing:

```mermaid
flowchart LR
    subgraph Guest["Guest Laptop (Linux / macOS / Windows — Zero Bindu Install)"]
        LOGS["Local Logs<br/>~/.claude · ~/.gemini/antigravity-cli<br/>AGENTS/CLAUDE/GEMINI/MEMORY.md"]
        CLI["quirebook-push (Pure Go CLI)<br/>Local Parser · Secret Scrubber<br/>Zero Raw Transcripts Uploaded"]
        BROWSER["Browser<br/>1-Screen Overview · Snapshot Mode<br/>Full Drill-Down Tabs"]
        LOGS --> CLI
    end

    subgraph Edge["Host Perimeter (Cloudflare Tunnel / Reverse Proxy + quirebook-gateway)"]
        GW["quirebook-gateway (Go)<br/>SHA-256 Token Auth (owners.json 0600)<br/>Forced owner_id & $group Stamping<br/>Server-Enforced Owner SQL Filters"]
    end

    subgraph Bindu["Private Bindu Root (127.0.0.1 — Least-Privilege 'application' User)"]
        MQTT["mqtt_integration (TLS :1885)<br/>bindu/in SEPN Ingress"]
        CEL["CEL Reactors (< 300 us)<br/>Twin · Handoff · Conflict · Drift"]
        SQL["Read-Only SQL API (TLS :8444)<br/>POST /api/v1/messages/sql"]
        MQTT --> CEL --> SQL
    end

    CLI -->|"HTTPS POST /api/v1/ingest<br/>Bearer qb_<owner>_..."| GW
    GW -->|"MQTT 3.1.1 over TLS (CA-verified)<br/>$group=quirebook-<owner>"| MQTT
    BROWSER -->|"HTTPS GET / & /api/v1/dashboard<br/>HttpOnly Session Cookie"| GW
    GW -->|"Owner-Scoped SELECT Only<br/>Zero Arbitrary SQL"| SQL
```

### Security & Privacy Guarantees

1. **Zero raw transcripts or source code leave the guest's machine:** `quirebook-push` uses only the Go standard library (zero third-party dependencies). It parses logs locally, never sends prompts, assistant replies, code snippets, diffs, terminal output, file contents, or `/home/<user>` absolute paths, and **never forwards guest uploads to external LLMs** (Gemini/Ollama only run on explicit local host `SessionTranscriptExtractRequest` events).
2. **Deterministic secret scrubbing (double-checked):** Both `quirebook-push` (client-side) and `quirebook-gateway` (server-side) deterministically redact private keys (`-----BEGIN ... PRIVATE KEY-----`), `sk-*`, `gh*_*`, AWS `AKIA/ASIA*`, Slack `xox*-*`, Google `AIza*`/`AQ.*`, `qb_*` tokens, JWTs (`eyJ...`), and `password/secret/token/api_key=...` patterns before anything reaches Bindu.
3. **Zero-Text Anonymous Mode (`--privacy-strict` / `QUIREBOOK_PRIVACY_STRICT=1`):** For guests working under client NDAs or regulated projects, `--privacy-strict` strips **all human-authored text, repository names, git branches, edited file paths, and hostnames** — reusing the agent's own conversation UUID (`conv:<uuid>`) as the session title so recommendations still map 1:1 to local sessions (`claude --resume <id>` / `~/.gemini/antigravity-cli/brain/<id>`).
4. **Full pre-upload auditability:** Any guest can inspect 100% of the exact JSON payload before a single byte hits the network via `quirebook-push --privacy-strict --dry-run --print-json`.
5. **True server-side owner isolation & unforgeable provenance:** Guests never receive Bindu credentials or direct SQL access. Each guest authenticates with a personal Bearer token stored **only as a SHA-256 digest** in `owners.json` (mode `0600`, hot-reloaded automatically). On `POST /api/v1/ingest`, `quirebook-gateway` forcibly stamps `author_id`, `author_name`, `$group = "quirebook-<owner>"`, `session_id = "<owner>:<sid>"`, and `project_id = "<owner>:<proj>"` before publishing via Bindu's official TLS `mqtt_integration` (`bindu/in`), and every dashboard query filters strictly on the authenticated owner via a least-privilege Bindu `application`-role account with Cluster Root CA verification.

#### Exact Data Transparency Matrix (Standard vs `--privacy-strict`)

| Field / Data Category | Standard Mode | `--privacy-strict` (Recommended for Confidential Work) |
| :--- | :--- | :--- |
| **Raw prompts, replies, code, diffs, file contents** | **Never uploaded** | **Never uploaded** |
| **Absolute paths (`/home/<user>/...`, `cwd`)** | **Never uploaded** | **Never uploaded** |
| **Known API keys, tokens, passwords, JWTs, PEMs** | Scrubbed locally (`[redacted]`) | Scrubbed locally + zero free text uploaded |
| **External LLM / Gemini forwarding** | **Never triggered** by `quirebook-push` | **Never triggered** by `quirebook-push` |
| **Session title (`title`)** | Scrubbed title or first 80 chars of first prompt | **Agent conversation UUID reused** (`conv:<uuid>` or `conv-<8hex>`) — **0 prompt text** |
| **Project (`project_id` / `project_name`)** | Repository folder name | **Deterministic SHA-256 hash** (`proj-<8hex>`) — correlates FinOps & audits with 0 repo/client names |
| **Machine label (`machine_id`)** | Sanitized hostname (or `--machine`) | **Deterministic SHA-256 hash** (`host-<8hex>`) unless `--machine` is explicitly set |
| **Git branch (`git_branch`)** | Active branch name | **Omitted** (`""`) |
| **Edited file paths (`files_edited_csv`)** | Relative paths within repo (for conflict radar) | **Omitted** (`""`) |
| **Fixed-context audit (`ProjectContextAudit`)** | Byte/token counts + generic filenames (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `MEMORY.md`, `.cursorrules`) | Same counts + generic tool filenames only (**never file contents**) |
| **Numeric FinOps & health telemetry** | Tokens, cache hit %, est. USD cost, handoff savings, prompt/turn counts, timestamps, format health | Same (100% full FinOps & handoff analytics preserved) |

### Quick Start for Guests (Third-Party Laptop — No Go Required)

Download the pre-built binary for your platform from [GitHub Releases](https://github.com/dtorreci/MAS-Quirebook/releases/latest) (`linux`/`darwin`/`windows`, `amd64`/`arm64`):

```bash
# macOS (Apple Silicon) — swap darwin_arm64 for darwin_amd64 or linux_amd64 / linux_arm64
curl -fsSL https://github.com/dtorreci/MAS-Quirebook/releases/latest/download/quirebook-push_darwin_arm64 -o quirebook-push
chmod +x quirebook-push

# 1. Preview locally first (zero network traffic; --privacy-strict reuses agent conversation UUIDs)
./quirebook-push --privacy-strict --projects-dir ~/projects --dry-run --print-json

# 2. Push telemetry to your private owner partition
./quirebook-push --privacy-strict \
  --gateway https://quirebook.your-domain.example \
  --token 'qb_<owner>_...' \
  --projects-dir ~/projects
```

*(On Windows PowerShell, download `quirebook-push_windows_amd64.exe` or `quirebook-push_windows_arm64.exe` from the [latest release](https://github.com/dtorreci/MAS-Quirebook/releases/latest) and run it directly. Prefer building from source? Run `go run ./cmd/quirebook-push` inside `tools/`.)*

Then open `https://quirebook.your-domain.example` in your browser and sign in with your personal token.

### Quick Start for Hosts (Bindu Operators)

- **Install as a persistent `systemd --user` service** behind Cloudflare Tunnel or any HTTPS reverse proxy (auto-fetches Bindu's CA from `/api/v1/ca.crt` and provisions a dedicated `application`-role Bindu user):
  ```bash
  ./tools/scripts/install_gateway_service.sh
  ```
- **Provision or rotate a guest token** (hot-reloaded immediately, zero restart needed):
  ```bash
  ./tools/scripts/add_owner.sh <guest_id> "<Display Name>" ~/.config/quirebook-gateway/owners.json
  ```
- **Inspect per-owner portal, login, and push activity** from `journald` (never logs tokens or hashes):
  ```bash
  ./tools/scripts/access_log.sh            # Summary by owner + last 30 events
  ./tools/scripts/access_log.sh --follow   # Live access stream
  ```
- **Run the live end-to-end isolation smoke test** against your running `bindu-root`:
  ```bash
  ./tools/scripts/smoke_test_live.sh
  ```

See [`tools/README.md`](tools/README.md) for full configuration flags and deployment details.

---

## License

Required Notice: Copyright (c) 2026 dtorreci (https://github.com/dtorreci)

This project is licensed under the **PolyForm Noncommercial License 1.0.0** — see [LICENSE](LICENSE) or <https://polyformproject.org/licenses/noncommercial/1.0.0>.

For commercial licenses or permissions outside the noncommercial scope, please contact **dtorreci** via GitHub (<https://github.com/dtorreci>).
