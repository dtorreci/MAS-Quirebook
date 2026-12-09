# MAS-Quirebook Standalone Tools (Owner-Isolated Sharing)

This zero-dependency Go module lets external collaborators analyze their own **Agy (Antigravity CLI)**, **Claude Code**, **OpenAI Codex CLI**, and **Cursor** sessions using your hosted Bindu `bindu-root`, while guaranteeing **strict per-owner data isolation**:

1. **`quirebook-push`** (runs on the guest's laptop — Linux, macOS, or Windows):
   - Scans local `~/.claude`, `~/.gemini/antigravity-cli/brain`, `~/.codex` (`$CODEX_HOME`), and `~/.cursor/projects/*/agent-transcripts` logs plus optional `--projects-dir` fixed-context files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `MEMORY.md`, `.cursorrules`, `.cursor/rules/*.mdc`).
   - Scrubs secrets deterministically on the guest's machine **before** upload.
   - **Never uploads raw transcripts, source code, or file contents** — only numeric FinOps telemetry and structural metadata.
   - Supports **`--privacy-strict`** (or `QUIREBOOK_PRIVACY_STRICT=1`) for **zero-text anonymous mode**: reuses the agent's conversation UUID/hash (`conv:<uuid>`) as the title, hashes project names (`proj-<8hex>`) and hostname (`host-<8hex>`), and omits git branches and edited file paths completely.
   - Supports `--dry-run` and `--dry-run --print-json` so any guest can audit every byte before sending.

2. **`quirebook-gateway`** (runs beside your `bindu-root`, exposed via Cloudflare Tunnel or reverse proxy):
   - Guests **never** receive Bindu root credentials or direct access to `/api/v1/messages/sql`.
   - Authenticates each guest via a personal Bearer token stored **only as SHA-256** in `owners.json` (mode `0600`).
   - `POST /api/v1/ingest` forcibly stamps `author_id`, `author_name`, `$group = "quirebook-<owner>"`, and namespaced `session_id` / `project_id`, then publishes validated SEPN envelopes into Bindu's official `mqtt_integration` TLS port (`bindu/in`).
   - `GET /` and `GET /api/v1/dashboard` render a private, browser-locale-aware dashboard executing strictly server-filtered read-only queries against Bindu's official `POST /api/v1/messages/sql` endpoint.
   - Logs structured access/auth events (`[portal]`, `[auth]`, `[dashboard]`, `[ingest]` with `CF-Connecting-IP` and `CF-IPCountry`, **never** tokens or hashes), inspectable via `./scripts/access_log.sh`.

---

## Privacy & Data Transparency (`Standard` vs `--privacy-strict`)

Nothing uploaded via `quirebook-push` is ever forwarded to an external LLM (it only emits `RawSessionDelta` and `ProjectContextAudit`, never `RawSessionTranscriptDigest`).

| Data Category | Standard Mode | `--privacy-strict` (`QUIREBOOK_PRIVACY_STRICT=1`) |
| :--- | :--- | :--- |
| **Raw transcripts, prompts, replies, code, diffs, file contents** | Never uploaded | Never uploaded |
| **Absolute paths (`/home/<user>/...`, `cwd`)** | Never uploaded | Never uploaded |
| **Known secrets (PEM keys, `sk-*`, `gh*_*`, `AKIA*`, `AIza*`, `AQ.*`, JWTs, `password=...`)** | Redacted locally & in gateway | Redacted + zero free text uploaded |
| **Session title (`title`)** | Scrubbed title / first 80 chars of first prompt | Reuses agent conversation hash (`conv:<uuid>` / `conv-<8hex>`) — **0 prompt text** |
| **Project (`project_id` / `project_name`)** | Repo folder name | Deterministic hash (`proj-<8hex>`) — keeps sessions & audits correlated with 0 repo/client names |
| **Machine (`machine_id`)** | Sanitized hostname (or `--machine`) | Deterministic hash (`host-<8hex>`) unless `--machine` is explicitly passed |
| **Git branch (`git_branch`) & edited files (`files_edited_csv`)** | Branch name + relative file paths | Omitted (`""`) |
| **Fixed-context audit (`ProjectContextAudit`)** | Byte/token counts + standard instruction filenames (`AGENTS.md`, `CLAUDE.md`, `.cursorrules`, etc.) | Same counts + generic tool filenames only (**never file contents**) |
| **Numeric FinOps & health metrics** | Tokens, cache hit %, est. USD cost, handoff savings, counts, timestamps, schema health | Same (100% preserved) |

Guests can verify every single field locally before uploading with:
```bash
./quirebook-push --privacy-strict --projects-dir ~/projects --dry-run --print-json
```

---

## Host Setup (Bindu Operator)

### 1. Build both binaries (zero third-party dependencies)

```bash
cd tools
go test ./...
go build -o bin/quirebook-gateway ./cmd/quirebook-gateway
go build -o bin/quirebook-push ./cmd/quirebook-push
```

### 2. Provision an owner token

```bash
./scripts/add_owner.sh alice "Alice" ./owners.json
```

Share the generated `qb_alice_...` token privately with the guest (only its SHA-256 digest is stored in `owners.json`).

### 3. Start `quirebook-gateway` next to `bindu-root`

Create a dedicated Bindu `application`-role service user (recommended, via `bindu-studio access-control add-user`), or use your operator credentials via environment variables:

```bash
export BINDU_AUTH_USER="quirebook-svc"
export BINDU_AUTH_PASS="<strong-password>"

./bin/quirebook-gateway \
  --listen 127.0.0.1:8787 \
  --owners ./owners.json \
  --bindu-mqtt 127.0.0.1:1885 \
  --bindu-sql https://127.0.0.1:8444/api/v1/messages/sql \
  --bindu-ca /path/to/bindu-ca.crt \
  --public-url https://quirebook.example.com
```

*(For quick local testing on loopback without importing the CA, pass `--bindu-insecure --secure-cookie=false`.)*

### 4. Expose via Cloudflare Tunnel (Optional)

Add a single HTTP route in your Cloudflare Tunnel pointing `https://quirebook.example.com` → `http://127.0.0.1:8787`. No extra MQTT port or self-signed CA installation is needed on guest laptops.

### 5. Monitor Guest Access & Auth Logs

```bash
./scripts/access_log.sh                       # Per-owner summary + last 30 events (7 days)
./scripts/access_log.sh --since "24 hours ago"
./scripts/access_log.sh --owner alice
./scripts/access_log.sh --follow              # Live tail
```

---

## Guest Usage (Third-Party Laptop — No Go Required)

Download the pre-built zero-dependency binary for your OS/architecture from [GitHub Releases](https://github.com/dtorreci/MAS-Quirebook/releases/latest) (`SHA256SUMS.txt` included):

| Platform | Binary |
| :--- | :--- |
| Linux (x86_64 / ARM64) | `quirebook-push_linux_amd64` / `quirebook-push_linux_arm64` |
| macOS (Apple Silicon / Intel) | `quirebook-push_darwin_arm64` / `quirebook-push_darwin_amd64` |
| Windows (x86_64 / ARM64) | `quirebook-push_windows_amd64.exe` / `quirebook-push_windows_arm64.exe` |

```bash
# Example: macOS Apple Silicon (replace darwin_arm64 with your platform)
curl -fsSL https://github.com/dtorreci/MAS-Quirebook/releases/latest/download/quirebook-push_darwin_arm64 -o quirebook-push
chmod +x quirebook-push

# 1. Inspect locally first (zero network traffic)
#    Use --privacy-strict (or QUIREBOOK_PRIVACY_STRICT=1) for zero-text anonymous mode:
#    - Reuses the agent's conversation UUID/hash as title (0 prompt text)
#    - Hashes project names & hostname deterministically (proj-<hash>, host-<hash>)
#    - Omits git branches and edited file paths completely
./quirebook-push --privacy-strict --projects-dir ~/projects --dry-run --print-json

# 2. Push redacted FinOps deltas to your isolated Bindu namespace
export QUIREBOOK_GATEWAY_URL="https://quirebook.example.com"
export QUIREBOOK_TOKEN="qb_alice_..."
./quirebook-push --privacy-strict --projects-dir ~/projects
```

*(Windows PowerShell: `Invoke-WebRequest https://github.com/dtorreci/MAS-Quirebook/releases/latest/download/quirebook-push_windows_amd64.exe -OutFile quirebook-push.exe`.)*

*(Omit `--privacy-strict` if you want readable repository names, git branches, scrubbed session titles, and concurrent file-edit conflict detection across your own live sessions.)*

Then open `https://quirebook.example.com` in your browser and sign in with your personal token to view **only your own** sessions, FinOps spend, counterfactual handoff savings, fixed-context audits, and alerts.
