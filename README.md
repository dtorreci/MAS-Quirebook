# MAS-Quirebook — Live Cost, Conflict & Handoff Control for Coding Agents

**A real-time, vendor-agnostic reinvention of [`bitnash-labs/quirebook`](https://github.com/bitnash-labs/quirebook) built on Bindu (`v0.52.520`).**

> **In plain English:** If you code with terminal AI assistants like **Claude Code** or **Antigravity (Agy)**, your work quickly scatters across dozens of sessions: context windows balloon past 200k tokens, cache misses waste money, and two sessions accidentally edit the same file.
>
> **MAS-Quirebook** watches your local coding sessions automatically, calculates how much money you would save by starting a fresh session (*handoff*), flags concurrent file edits in real time, measures the hidden token cost of your `AGENTS.md`/`CLAUDE.md` files, summarizes sessions using **any AI model** (Google Gemini, local Ollama, etc.), and gives your team live dashboards and a shared Kanban board — **without ever storing or sharing your raw chat transcripts**.

![Multi-Agent Sessions & Handoff Radar](docs/img/01-today-sessions.svg)

> **Status:** Release v1.0.0 — live-verified on `bindu-studio v0.52.520` (47 real Agy sessions + 12 repositories scanned in 0.32s, live Gemini 3.5 Flash Lite summarization verified, and 100% offline preflight validation passing).

---

## 1. Why Rebuild Quirebook on Bindu?

The original [`quirebook`](https://github.com/bitnash-labs/quirebook) is a great local-first Python tool for Claude Code, and we share its core philosophy (local sovereignty, zero SaaS lock-in, and keeping AI strictly as a helper). Rebuilding it on **Bindu** lifts three structural ceilings as soon as you move beyond one developer and one tool:

1. **Works across multiple coding agents:** Not locked to Claude Code's `.jsonl` format or Anthropic's `claude -p`. Reads **Claude Code** and **Agy / Antigravity** side by side (and is straightforward to extend to Gemini CLI or Codex), while letting **any model** (Google Gemini, local Ollama, vLLM, OpenAI…) write the summaries.
2. **Real-time events instead of polling & Git hacks:** Replaces 30-second UI polling, 10-minute Git sync loops, and four separate local stores (`index.db`, `state.db`, JSON configs, and a Git branch) with one append-only event log and instant reactive rules (`< 300 µs`).
3. **AI kept strictly on a leash:** Regular deterministic code handles parsing, secret redaction, cost math, conflict detection, sharing privacy rules, and Kanban WIP limits. The AI model **only** extracts a structured JSON summary from an already-redacted transcript — it never decides workflow or mutates board state.

---

## 2. Plain-English Glossary (60-Second Primer)

New to Bindu or multi-agent systems? Here is every technical term used below, translated into everyday engineering language:

| Term | Plain-English meaning |
| :--- | :--- |
| **Bindu** | A local-first event platform (runs on your machine or edge box) where small, independent rules react to typed JSON events in real time. |
| **BPR Plugin (`bindu-quirebook-plugin`)** | A self-contained Go module managed by Bindu that reads local coding-agent log files, strips secrets (`[redacted]`), and emits clean events onto the bus. |
| **CEL Reactor** | A tiny, fast `if → then` rule written in Google CEL (no AI, runs in microseconds) that filters, calculates, validates, or triggers the next event. |
| **Semantic AI Reactor** | A tightly constrained LLM call (Gemini, Ollama, etc.) that must return a strict JSON schema. Its only job is reading text and extracting structured facts — never routing or deciding actions. |
| **Digital Twin (`retention=1`)** | The latest known snapshot of a single entity (one coding session, one repository, or one Kanban card) kept in Bindu's event log. |
| **Zero-RAG SQL** | Checking recent state via a direct SQL query on Bindu's local event log (`v_messages`) — faster, cheaper, and 100% deterministic compared to vector databases / RAG. |
| **Handoff & Counterfactual Savings** | Starting a clean new session from a compact summary instead of dragging 200k+ tokens forward. We replay your real token history to calculate what cutting at 200k *would have* saved (and how many tokens the new session can re-read before breaking even). |
| **Fixed-Context Token Tax** | The tokens you pay on *every single turn* just from always-loaded instruction files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `MEMORY.md`). |
| **Stricter-Only Policy Lattice** | Your team chooses a sharing baseline (`off`, `review`, or `auto`), and any developer can choose to be *more* private locally (`off` or `review`), never less private than the team rule. |
| **Schema Drift Sentinel** | Upstream coding tools change their undocumented log formats over time; instead of crashing, the parser counts unknown/broken lines and raises an alert (`FormatDriftAlert`). |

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
