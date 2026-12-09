package main

const portalHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>MAS-Quirebook — Private Owner Dashboard</title>
<style>
  :root {
    --bg: #0b1120;
    --panel: #111827;
    --panel2: #1e293b;
    --border: #263248;
    --text: #e2e8f0;
    --muted: #94a3b8;
    --accent: #38bdf8;
    --green: #34d399;
    --amber: #fbbf24;
    --red: #f87171;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Inter, sans-serif;
    background: var(--bg);
    color: var(--text);
    line-height: 1.4;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 12px 20px;
    background: var(--panel);
    border-bottom: 1px solid var(--border);
  }
  .brand { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .brand h1 { margin: 0; font-size: 17px; font-weight: 700; letter-spacing: -0.01em; }
  .badge {
    display: inline-flex; align-items: center; gap: 5px;
    font-size: 11px; font-weight: 600; padding: 3px 9px; border-radius: 999px;
    background: rgba(56, 189, 248, 0.14); color: var(--accent); border: 1px solid rgba(56, 189, 248, 0.35);
    white-space: nowrap;
  }
  .badge.green { background: rgba(52, 211, 153, 0.14); color: var(--green); border-color: rgba(52, 211, 153, 0.35); }
  .badge.amber { background: rgba(251, 191, 36, 0.14); color: var(--amber); border-color: rgba(251, 191, 36, 0.35); }
  .badge.red   { background: rgba(248, 113, 113, 0.14); color: var(--red); border-color: rgba(248, 113, 113, 0.35); }
  .controls { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  button {
    cursor: pointer; font: inherit; font-size: 12px; font-weight: 600;
    padding: 6px 12px; border-radius: 8px; border: 1px solid var(--border);
    background: var(--panel2); color: var(--text);
  }
  button.primary { background: #0284c7; border-color: #38bdf8; color: #fff; }
  button.active-toggle { background: rgba(56, 189, 248, 0.18); border-color: var(--accent); color: var(--accent); }
  button:hover { filter: brightness(1.1); }

  main { max-width: 1420px; margin: 0 auto; padding: 16px 20px; }

  .login-card {
    max-width: 460px; margin: 64px auto; padding: 28px;
    background: var(--panel); border: 1px solid var(--border); border-radius: 14px;
  }
  .login-card h2 { margin: 0 0 8px; font-size: 20px; }
  .login-card p { margin: 0 0 18px; color: var(--muted); font-size: 14px; }
  input[type=password], input[type=text], input[type=search] {
    width: 100%; padding: 9px 12px; border-radius: 8px;
    border: 1px solid var(--border); background: var(--bg); color: var(--text);
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 13px;
  }
  .error-box {
    margin-top: 12px; padding: 10px 12px; border-radius: 8px;
    background: rgba(248, 113, 113, 0.12); border: 1px solid rgba(248, 113, 113, 0.4);
    color: var(--red); font-size: 13px; display: none;
  }

  /* Navigation Tabs */
  .tabs {
    display: flex; align-items: center; gap: 6px; flex-wrap: wrap;
    margin-bottom: 14px; border-bottom: 1px solid var(--border); padding-bottom: 10px;
  }
  .tab {
    background: transparent; border: 1px solid transparent; color: var(--muted);
    padding: 6px 12px; border-radius: 8px; font-size: 13px; font-weight: 600;
  }
  .tab:hover { color: var(--text); background: rgba(30, 41, 59, 0.55); filter: none; }
  .tab.active {
    color: #fff; background: rgba(2, 132, 199, 0.25); border-color: rgba(56, 189, 248, 0.5);
  }
  .tab .cnt {
    margin-left: 5px; font-size: 11px; padding: 1px 6px; border-radius: 999px;
    background: rgba(148, 163, 184, 0.15); color: var(--muted);
  }
  .tab.active .cnt { background: rgba(56, 189, 248, 0.25); color: #bae6fd; }
  .tab .cnt.hot { background: rgba(251, 191, 36, 0.2); color: var(--amber); }

  /* KPI Strip */
  .kpis {
    display: grid; grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 12px; margin-bottom: 14px;
  }
  @media (max-width: 960px) { .kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .kpi {
    background: var(--panel); border: 1px solid var(--border); border-radius: 11px; padding: 12px 14px;
  }
  .kpi.clickable { cursor: pointer; transition: border-color .15s; }
  .kpi.clickable:hover { border-color: var(--accent); }
  .kpi .label { font-size: 11px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
  .kpi .val { font-size: 24px; font-weight: 700; margin-top: 3px; line-height: 1.15; }
  .kpi .sub { font-size: 11px; color: var(--muted); margin-top: 3px; }

  /* 1-Screen Executive Bento Grid */
  .bento {
    display: grid;
    grid-template-columns: minmax(0, 1.32fr) minmax(0, 1fr);
    gap: 14px;
    align-items: start;
  }
  .bento-col { display: flex; flex-direction: column; gap: 14px; }
  @media (max-width: 1080px) { .bento { grid-template-columns: 1fr; } }

  .section {
    background: var(--panel); border: 1px solid var(--border); border-radius: 11px;
    overflow: hidden;
  }
  .section-head {
    display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px;
    padding: 10px 14px; border-bottom: 1px solid var(--border); background: rgba(30, 41, 59, 0.45);
  }
  .section-head h2 { margin: 0; font-size: 13.5px; font-weight: 700; }
  .section-head .hint { font-size: 11px; color: var(--muted); }
  .link-btn {
    background: none; border: none; color: var(--accent); font-size: 12px; font-weight: 600;
    padding: 2px 6px; cursor: pointer;
  }
  .link-btn:hover { text-decoration: underline; filter: none; }

  /* Actionable Savings Playbook */
  .tips { display: flex; flex-direction: column; gap: 8px; padding: 11px 14px; }
  .tips-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 12px; padding: 14px; }
  .tip {
    display: flex; align-items: flex-start; gap: 10px;
    padding: 9px 11px; border-radius: 9px;
    background: rgba(15, 23, 42, 0.72); border: 1px solid var(--border);
  }
  .tip.warn { border-left: 3px solid var(--amber); }
  .tip.good { border-left: 3px solid var(--green); }
  .tip.crit { border-left: 3px solid var(--red); }
  .tip-title { font-size: 12.5px; font-weight: 700; color: var(--text); }
  .tip-body { font-size: 11.5px; color: var(--muted); margin-top: 2px; }
  .tip-impact { font-size: 11px; font-weight: 700; color: var(--green); margin-top: 4px; }

  .table-wrap { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 12.5px; }
  th, td { text-align: left; padding: 7.5px 11px; border-bottom: 1px solid var(--border); vertical-align: middle; }
  th { color: var(--muted); font-weight: 600; font-size: 11px; white-space: nowrap; background: rgba(15, 23, 42, 0.6); }
  tr:last-child td { border-bottom: none; }
  tr:hover td { background: rgba(56, 189, 248, 0.04); }
  .num { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; }
  .title-cell { max-width: 280px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .reason-cell { max-width: 360px; font-size: 11.5px; color: var(--muted); line-height: 1.35; }
  .empty { padding: 18px; color: var(--muted); font-size: 12.5px; text-align: center; }

  .bars { padding: 11px 14px; display: flex; flex-direction: column; gap: 8px; }
  .bar-row { display: grid; grid-template-columns: 150px 1fr 125px; gap: 10px; align-items: center; font-size: 12px; }
  .bar-name { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .bar-track { height: 11px; background: var(--panel2); border-radius: 999px; overflow: hidden; position: relative; }
  .bar-fill { height: 100%; background: linear-gradient(90deg, #0284c7, #38bdf8); border-radius: 999px; }
  .bar-save { height: 100%; background: var(--green); border-radius: 999px; position: absolute; top: 0; left: 0; opacity: 0.78; }

  .filter-bar { display: flex; gap: 10px; align-items: center; padding: 10px 14px; border-bottom: 1px solid var(--border); }
  .filter-bar input { max-width: 320px; font-family: inherit; }

  pre.cli-box {
    margin: 0; padding: 14px 16px; background: #070b14; color: #93c5fd;
    font-size: 12px; overflow-x: auto;
  }
  .snapshot-footer {
    display: none; margin-top: 10px; font-size: 11px; color: var(--muted);
    justify-content: space-between; align-items: center;
  }

  /* Snapshot Mode: clean 1-screen screenshot card */
  body.snapshot header { padding: 9px 18px; }
  body.snapshot main { padding: 11px 18px; max-width: 1380px; }
  body.snapshot .tabs { display: none; }
  body.snapshot .hide-in-snapshot { display: none !important; }
  body.snapshot .snapshot-footer { display: flex; }
  body.snapshot .kpi { padding: 9px 12px; }
  body.snapshot .kpi .val { font-size: 21px; }
  body.snapshot th, body.snapshot td { padding: 6px 10px; }
  body.snapshot .tip { padding: 7px 10px; }

  .hidden { display: none !important; }
</style>
</head>
<body>
<header>
  <div class="brand">
    <h1>MAS-Quirebook</h1>
    <span class="badge green">Owner-Isolated · Bindu Fabric</span>
    <span id="owner-badge" class="badge hidden"></span>
  </div>
  <div id="top-controls" class="controls hidden">
    <span id="updated-at" style="font-size:11.5px;color:var(--muted)"></span>
    <button id="snapshot-btn" onclick="toggleSnapshot()" title="Fit executive overview into one clean screenshot with zero scroll">Snapshot Mode</button>
    <button class="hide-in-snapshot" onclick="loadDashboard()">Refresh</button>
    <button class="hide-in-snapshot" onclick="logout()">Sign Out</button>
  </div>
</header>

<main>
  <section id="login-view" class="login-card">
    <h2>Sign in with your Owner Token</h2>
    <p>This portal enforces strict server-side owner isolation on top of Bindu Sovereign AI Fabric. You only ever see your own coding-agent sessions, FinOps telemetry, and context audits.</p>
    <form onsubmit="submitLogin(event)">
      <label style="display:block;font-size:12px;color:var(--muted);margin-bottom:6px">Personal Token (provided by host)</label>
      <input id="token-input" type="password" placeholder="qb_yourname_..." autocomplete="current-password" required />
      <div style="margin-top:14px">
        <button type="submit" class="primary" style="width:100%">Unlock My Dashboard</button>
      </div>
    </form>
    <div id="login-error" class="error-box"></div>
  </section>

  <section id="app-view" class="hidden">
    <nav class="tabs" id="nav-tabs">
      <button class="tab active" data-tab="overview" onclick="switchTab('overview')">Overview</button>
      <button class="tab" data-tab="handoffs" onclick="switchTab('handoffs')">Handoffs &amp; Savings <span class="cnt hot" id="cnt-handoffs">0</span></button>
      <button class="tab" data-tab="sessions" onclick="switchTab('sessions')">Sessions <span class="cnt" id="cnt-sessions">0</span></button>
      <button class="tab" data-tab="finops" onclick="switchTab('finops')">FinOps <span class="cnt" id="cnt-finops">0</span></button>
      <button class="tab" data-tab="context" onclick="switchTab('context')">Context Audit <span class="cnt" id="cnt-context">0</span></button>
      <button class="tab" data-tab="alerts" onclick="switchTab('alerts')">Conflicts &amp; Drift <span class="cnt" id="cnt-alerts">0</span></button>
      <button class="tab" data-tab="cli" onclick="switchTab('cli')">CLI Push</button>
    </nav>

    <!-- Always-visible KPI Strip -->
    <div class="kpis">
      <div class="kpi clickable" onclick="switchTab('sessions')">
        <div class="label">My Sessions</div>
        <div class="val" id="kpi-sessions">0</div>
        <div class="sub" id="kpi-live">0 live now</div>
      </div>
      <div class="kpi clickable" onclick="switchTab('finops')">
        <div class="label">Est. Spend (USD)</div>
        <div class="val" id="kpi-cost">0</div>
        <div class="sub">API-equivalent cost</div>
      </div>
      <div class="kpi clickable" onclick="switchTab('handoffs')" title="Click to inspect sessions ready for handoff and savings tips">
        <div class="label">Handoff Savings</div>
        <div class="val" style="color:var(--green)" id="kpi-savings">0</div>
        <div class="sub" id="kpi-handoffs">0 handoffs advised</div>
      </div>
      <div class="kpi clickable" onclick="switchTab('context')">
        <div class="label">Heavy Context Repos</div>
        <div class="val" style="color:var(--amber)" id="kpi-heavy">0</div>
        <div class="sub">Fixed prompt &gt; 2.500 tok</div>
      </div>
      <div class="kpi clickable" onclick="switchTab('alerts')">
        <div class="label">Conflicts / Drift</div>
        <div class="val" id="kpi-alerts">0 / 0</div>
        <div class="sub">Zero-AI CEL guards</div>
      </div>
    </div>

    <!-- TAB 1: 1-Screen Executive Overview -->
    <div id="tab-overview" class="bento">
      <div class="bento-col">
        <div class="section">
          <div class="section-head">
            <h2>Top Sessions &amp; Handoff Radar</h2>
            <button class="link-btn hide-in-snapshot" onclick="switchTab('sessions')" id="ov-more-sessions">View all &rarr;</button>
          </div>
          <div class="table-wrap" id="ov-sessions-wrap"></div>
        </div>

        <div class="section">
          <div class="section-head">
            <h2>How to Save More — Actionable Recommendations</h2>
            <button class="link-btn hide-in-snapshot" onclick="switchTab('handoffs')">Open Handoff Playbook &rarr;</button>
          </div>
          <div class="tips" id="ov-tips-wrap"></div>
        </div>
      </div>

      <div class="bento-col">
        <div class="section">
          <div class="section-head">
            <h2>Top Projects: Spend vs. Handoff Savings</h2>
            <button class="link-btn hide-in-snapshot" onclick="switchTab('finops')">All projects &rarr;</button>
          </div>
          <div id="ov-finops-wrap"></div>
        </div>

        <div class="section">
          <div class="section-head">
            <h2>Fixed-Context Token Tax (Top Repos)</h2>
            <button class="link-btn hide-in-snapshot" onclick="switchTab('context')">All repos &rarr;</button>
          </div>
          <div class="table-wrap" id="ov-context-wrap"></div>
        </div>
      </div>
    </div>

    <!-- TAB 2: Handoffs & Savings Playbook -->
    <div id="tab-handoffs" class="bento-col hidden">
      <div class="section">
        <div class="section-head">
          <h2>Actionable Cost-Saving Playbook (Deterministic FinOps Analysis)</h2>
          <span class="hint">Computed directly from your sessions, cache hit ratios, and fixed-context weights</span>
        </div>
        <div class="tips-grid" id="full-tips-wrap"></div>
      </div>

      <div class="section">
        <div class="section-head">
          <h2>Sessions Advised for Handoff (Bindu CEL &ldquo;quirebook-handoff-advisor&rdquo;)</h2>
          <span class="hint">Start a fresh session with a ~3.000-token summary before context &amp; cache rewrites compound</span>
        </div>
        <div class="table-wrap" id="handoffs-wrap"></div>
      </div>
    </div>

    <!-- TAB 3: Full Sessions -->
    <div id="tab-sessions" class="section hidden">
      <div class="section-head">
        <h2>All Multi-Agent Sessions &amp; Handoff Radar</h2>
        <span class="hint">Hover headers for metric definitions · Locale: <span id="locale-tag"></span></span>
      </div>
      <div class="filter-bar">
        <input type="search" id="session-search" placeholder="Filter by project, title, or provider..." oninput="renderFullSessions()" />
        <label style="font-size:12px;color:var(--muted);display:flex;align-items:center;gap:6px;cursor:pointer">
          <input type="checkbox" id="handoff-only" onchange="renderFullSessions()" /> Handoff advised only
        </label>
      </div>
      <div class="table-wrap" id="sessions-wrap"></div>
    </div>

    <!-- TAB 4: Full FinOps -->
    <div id="tab-finops" class="section hidden">
      <div class="section-head">
        <h2>Spend &amp; Counterfactual Handoff Savings by Project</h2>
        <span class="hint">Blue = estimated total spend · Green overlay = savings if handed off at 200k tokens</span>
      </div>
      <div id="finops-wrap"></div>
    </div>

    <!-- TAB 5: Full Context Audit -->
    <div id="tab-context" class="section hidden">
      <div class="section-head">
        <h2>Fixed-Context Token Tax Audit (AGENTS.md / CLAUDE.md / GEMINI.md / MEMORY.md)</h2>
        <span class="hint">Target &le; 2.500 fixed tokens loaded on every agent turn</span>
      </div>
      <div class="table-wrap" id="context-wrap"></div>
    </div>

    <!-- TAB 6: Conflicts & Drift -->
    <div id="tab-alerts" class="section hidden">
      <div class="section-head">
        <h2>File Conflict Radar &amp; Format Drift Sentinel</h2>
        <span class="hint">Scoped strictly to your own projects &amp; sessions (Zero-AI CEL)</span>
      </div>
      <div class="table-wrap" id="alerts-wrap"></div>
    </div>

    <!-- TAB 7: CLI Push -->
    <div id="tab-cli" class="section hidden">
      <div class="section-head">
        <h2>Push Fresh Telemetry from Your Laptop (Zero Raw Transcripts Uploaded)</h2>
        <span class="hint">Scans ~/.claude and ~/.gemini/antigravity-cli/brain locally and scrubs secrets before upload</span>
      </div>
      <pre class="cli-box" id="cli-snippet"></pre>
    </div>

    <div class="snapshot-footer">
      <span>MAS-Quirebook · Sovereign Coding-Agent Governance &amp; FinOps on Bindu AI Fabric</span>
      <span>Zero raw transcripts uploaded · Strict server-side owner isolation</span>
    </div>
  </section>
</main>

<script>
const userLocale = navigator.language || 'es-ES';
const intFmt = new Intl.NumberFormat(userLocale, { maximumFractionDigits: 0 });
const dec1Fmt = new Intl.NumberFormat(userLocale, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
const dec2Fmt = new Intl.NumberFormat(userLocale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });

let lastData = null;
let currentTab = 'overview';

function esc(v) {
  return String(v ?? '').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}
function fmtInt(n) { return intFmt.format(Number(n || 0)); }
function fmtPct(n) { return dec1Fmt.format(Number(n || 0)) + ' %'; }
function fmtUSD(n) { return dec2Fmt.format(Number(n || 0)) + ' $'; }
function fmtTS(s) {
  if (!s) return '';
  const d = new Date(s);
  return isNaN(d.getTime()) ? esc(s) : d.toLocaleString(userLocale, { month:'2-digit', day:'2-digit', hour:'2-digit', minute:'2-digit' });
}

function switchTab(name) {
  currentTab = name;
  ['overview','handoffs','sessions','finops','context','alerts','cli'].forEach(t => {
    document.getElementById('tab-' + t).classList.toggle('hidden', t !== name);
  });
  document.querySelectorAll('#nav-tabs .tab').forEach(btn => {
    btn.classList.toggle('active', btn.dataset.tab === name);
  });
}

function toggleSnapshot() {
  const on = document.body.classList.toggle('snapshot');
  const btn = document.getElementById('snapshot-btn');
  btn.classList.toggle('active-toggle', on);
  btn.textContent = on ? 'Exit Snapshot' : 'Snapshot Mode';
  if (on && currentTab !== 'overview') {
    switchTab('overview');
  }
}

async function submitLogin(ev) {
  ev.preventDefault();
  const errEl = document.getElementById('login-error');
  errEl.style.display = 'none';
  const token = document.getElementById('token-input').value.trim();
  const res = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify({ token })
  });
  if (!res.ok) {
    const data = await res.json().catch(() => ({}));
    errEl.textContent = data.error || 'Invalid token';
    errEl.style.display = 'block';
    return;
  }
  document.getElementById('token-input').value = '';
  await loadDashboard();
}

async function logout() {
  await fetch('/api/v1/auth/logout', { method: 'POST', credentials: 'same-origin' });
  document.body.classList.remove('snapshot');
  document.getElementById('app-view').classList.add('hidden');
  document.getElementById('top-controls').classList.add('hidden');
  document.getElementById('owner-badge').classList.add('hidden');
  document.getElementById('login-view').classList.remove('hidden');
}

function buildRecommendations(data) {
  const tips = [];
  const sessions = data.sessions || [];
  const audits = data.context_audits || [];
  const conflicts = data.conflicts || [];
  const handoffSessions = sessions.filter(s => Number(s.handoff_rec) > 0);
  const totalSave = handoffSessions.reduce((acc, s) => acc + Math.max(0, Number(s.est_savings_usd || 0)), 0);

  if (handoffSessions.length > 0) {
    const top = [...handoffSessions].sort((a, b) => Number(b.est_savings_usd || 0) - Number(a.est_savings_usd || 0))[0];
    tips.push({
      level: 'warn',
      title: 'Hand off ' + fmtInt(handoffSessions.length) + ' overgrown session(s) (>= 200k tokens)',
      body: 'Biggest win: "' + (top.project_name || 'workspace') + '" (' + fmtInt(top.context_tokens) + ' tok). Summarize current state + open steps into a ~3.000-token handoff prompt and start fresh instead of paying repeated full-context cache rewrites.',
      impact: 'Est. counterfactual savings: ' + fmtUSD(totalSave)
    });
  } else if (sessions.length > 0) {
    tips.push({
      level: 'good',
      title: 'Session context sizes are healthy',
      body: 'None of your active sessions have crossed the 200k handoff threshold yet. Keep slicing multi-hour tasks into focused sessions.',
      impact: '0 urgent handoffs'
    });
  }

  const lowCache = sessions.filter(s => Number(s.context_tokens) >= 40000 && Number(s.cache_pct) < 70);
  if (lowCache.length > 0) {
    const worst = [...lowCache].sort((a, b) => Number(a.cache_pct) - Number(b.cache_pct))[0];
    tips.push({
      level: 'warn',
      title: 'Improve prompt cache hit on ' + fmtInt(lowCache.length) + ' session(s) (< 70 %)',
      body: 'Lowest cache ratio: "' + (worst.project_name || 'workspace') + '" (' + fmtPct(worst.cache_pct) + '). Avoid editing always-loaded instruction files mid-session and start a new chat when switching topics or git branches.',
      impact: 'Cache reads cost ~4x–10x less than uncached input'
    });
  } else if (sessions.length > 0) {
    const avgCache = sessions.reduce((a, s) => a + Number(s.cache_pct || 0), 0) / sessions.length;
    tips.push({
      level: 'good',
      title: 'Strong prompt cache discipline (' + fmtPct(avgCache) + ' avg)',
      body: 'Your sessions reuse cached prefixes effectively, avoiding unnecessary full-prompt re-tokenization.',
      impact: 'Healthy (> 70 % target)'
    });
  }

  const heavyRepos = audits.filter(a => Number(a.heavy_warn) > 0);
  if (heavyRepos.length > 0) {
    const topRepo = heavyRepos[0];
    const excessPer100 = Math.max(0, Number(topRepo.fixed_tokens) - 2500) * 100;
    tips.push({
      level: 'crit',
      title: 'Trim fixed context in ' + heavyRepos.map(r => r.project_name).slice(0, 2).join(', '),
      body: '"' + topRepo.project_name + '" loads ' + fmtInt(topRepo.fixed_tokens) + ' tokens on EVERY turn (' + (topRepo.files_audited || 'AGENTS/CLAUDE.md') + '). Move long specs/examples into linked docs loaded only on demand.',
      impact: 'Cutting to <= 2.500 tok saves ~' + fmtInt(excessPer100) + ' tok per 100 turns'
    });
  }

  if (conflicts.length > 0) {
    tips.push({
      level: 'crit',
      title: 'Isolate ' + fmtInt(conflicts.length) + ' concurrent file-edit conflict(s)',
      body: 'Parallel sessions modified overlapping files. Use separate git worktrees per coding agent to prevent wasted rework and merge regressions.',
      impact: 'Zero-AI CEL conflict guard'
    });
  }

  return tips;
}

async function loadDashboard() {
  const res = await fetch('/api/v1/dashboard', { credentials: 'same-origin' });
  if (res.status === 401) {
    document.getElementById('login-view').classList.remove('hidden');
    document.getElementById('app-view').classList.add('hidden');
    return;
  }
  if (!res.ok) {
    alert('Failed to load dashboard: HTTP ' + res.status);
    return;
  }
  lastData = await res.json();
  const data = lastData;

  document.getElementById('login-view').classList.add('hidden');
  document.getElementById('app-view').classList.remove('hidden');
  document.getElementById('top-controls').classList.remove('hidden');

  const ob = document.getElementById('owner-badge');
  ob.textContent = 'Owner: ' + data.owner.display_name;
  ob.classList.remove('hidden');
  document.getElementById('updated-at').textContent = 'Updated ' + fmtTS(data.generated_at);
  document.getElementById('locale-tag').textContent = userLocale;

  const k = data.kpis;
  document.getElementById('kpi-sessions').textContent = fmtInt(k.total_sessions);
  document.getElementById('kpi-live').textContent = fmtInt(k.live_sessions) + ' live now';
  document.getElementById('kpi-cost').textContent = fmtUSD(k.total_cost_usd);
  document.getElementById('kpi-savings').textContent = fmtUSD(k.potential_savings_usd);
  document.getElementById('kpi-handoffs').textContent = fmtInt(k.handoffs_recommended) + ' handoffs advised';
  document.getElementById('kpi-heavy').textContent = fmtInt(k.heavy_context_repos);
  document.getElementById('kpi-alerts').textContent = fmtInt(k.active_conflicts) + ' / ' + fmtInt(k.format_drift_alerts);

  const sessions = data.sessions || [];
  const finops = data.finops || [];
  const audits = data.context_audits || [];
  const conflicts = data.conflicts || [];
  const drifts = data.format_alerts || [];

  // Prefer live CEL HandoffRecommendation rows; fall back to flagged AgentSessionTwin rows if none emitted yet
  let handoffs = data.handoffs || [];
  if (!handoffs.length) {
    handoffs = sessions.filter(s => Number(s.handoff_rec) > 0).map(s => ({
      advised_at: s.updated_at,
      session_id: s.session_id,
      project_name: s.project_name,
      title: s.title,
      provider: s.provider,
      context_tokens: s.context_tokens,
      cache_pct: s.cache_pct,
      cost_usd: s.cost_usd,
      estimated_savings_usd: s.est_savings_usd,
      reread_breakeven_tokens: s.reread_breakeven_tokens,
      reason: Number(s.context_tokens) >= 200000
        ? 'Context reached ' + fmtInt(s.context_tokens) + ' tokens (>= 200k). Hand off with a ~3k-token summary to avoid full cache rewrites.'
        : 'Heavy context with low cache efficiency (' + fmtPct(s.cache_pct) + '). Start a clean handoff session.'
    }));
  }

  document.getElementById('cnt-handoffs').textContent = handoffs.length;
  document.getElementById('cnt-sessions').textContent = sessions.length;
  document.getElementById('cnt-finops').textContent = finops.length;
  document.getElementById('cnt-context').textContent = audits.length;
  document.getElementById('cnt-alerts').textContent = conflicts.length + drifts.length;
  document.getElementById('ov-more-sessions').textContent = 'View all ' + sessions.length + ' \u2192';

  const tips = buildRecommendations(data);

  // Overview (1-screen compact)
  renderOverviewSessions(sessions.slice(0, 6));
  renderTipsInto('ov-tips-wrap', tips.slice(0, 3));
  renderFinOpsInto('ov-finops-wrap', finops.slice(0, 5));
  renderContextInto('ov-context-wrap', audits.slice(0, 4), true);

  // Full tabs
  renderTipsInto('full-tips-wrap', tips);
  renderHandoffs(handoffs);
  renderFullSessions();
  renderFinOpsInto('finops-wrap', finops);
  renderContextInto('context-wrap', audits, false);
  renderAlerts(conflicts, drifts);

  const origin = window.location.origin;
  document.getElementById('cli-snippet').textContent =
    '# 1. Preview locally first (zero network traffic)\n' +
    'quirebook-push --projects-dir ~/projects --dry-run\n\n' +
    '# 2. Push redacted FinOps deltas to your isolated Bindu partition\n' +
    'export QUIREBOOK_GATEWAY_URL="' + origin + '"\n' +
    'export QUIREBOOK_TOKEN="<your-personal-token>"\n' +
    'quirebook-push --projects-dir ~/projects';
}

function renderTipsInto(targetId, tips) {
  const el = document.getElementById(targetId);
  if (!tips.length) {
    el.innerHTML = '<div class="empty">Upload sessions with <code>quirebook-push</code> to get personalized FinOps recommendations.</div>';
    return;
  }
  el.innerHTML = tips.map(t =>
    '<div class="tip ' + esc(t.level) + '"><div>' +
      '<div class="tip-title">' + esc(t.title) + '</div>' +
      '<div class="tip-body">' + esc(t.body) + '</div>' +
      '<div class="tip-impact">' + esc(t.impact) + '</div>' +
    '</div></div>'
  ).join('');
}

function renderHandoffs(rows) {
  const el = document.getElementById('handoffs-wrap');
  if (!rows.length) {
    el.innerHTML = '<div class="empty">No sessions currently require a handoff. All active sessions are below 200k tokens with healthy prompt caching.</div>';
    return;
  }
  let html = '<table><thead><tr>' +
    '<th>Project &amp; Session</th>' +
    '<th>Provider</th>' +
    '<th class="num" title="Active context window size">Context Tok</th>' +
    '<th class="num" title="Prompt cache hit ratio">Cache %</th>' +
    '<th class="num" title="Cumulative session spend">Spend</th>' +
    '<th class="num" title="Counterfactual USD saved if handed off at 200k">Est. Savings</th>' +
    '<th class="num" title="Tokens the fresh session can re-read before savings break even">Re-read Budget</th>' +
    '<th>CEL Advisory &amp; Action</th>' +
    '</tr></thead><tbody>';
  for (const r of rows) {
    html += '<tr>' +
      '<td class="title-cell"><strong>' + esc(r.project_name) + '</strong><br/><span style="color:var(--muted);font-size:11.5px">' + esc(r.title) + '</span></td>' +
      '<td><span class="badge">' + esc(r.provider) + '</span></td>' +
      '<td class="num"><strong>' + fmtInt(r.context_tokens) + '</strong></td>' +
      '<td class="num">' + fmtPct(r.cache_pct) + '</td>' +
      '<td class="num">' + fmtUSD(r.cost_usd) + '</td>' +
      '<td class="num" style="color:var(--green);font-weight:700">' + fmtUSD(r.estimated_savings_usd) + '</td>' +
      '<td class="num">' + (Number(r.reread_breakeven_tokens) > 0 ? fmtInt(r.reread_breakeven_tokens) + ' tok' : '\u2014') + '</td>' +
      '<td class="reason-cell">' + esc(r.reason) + '</td>' +
      '</tr>';
  }
  html += '</tbody></table>';
  el.innerHTML = html;
}

function renderOverviewSessions(rows) {
  const el = document.getElementById('ov-sessions-wrap');
  if (!rows.length) {
    el.innerHTML = '<div class="empty">No sessions uploaded yet. Run <code>quirebook-push</code> from your laptop.</div>';
    return;
  }
  let html = '<table><thead><tr>' +
    '<th>Project &amp; Title</th>' +
    '<th class="num" title="Active context window (handoff >= 200k)">Context</th>' +
    '<th class="num" title="Prompt cache hit ratio">Cache</th>' +
    '<th class="num" title="Estimated spend">Spend</th>' +
    '<th class="num" title="Counterfactual handoff savings">Savings</th>' +
    '<th>Status</th>' +
    '</tr></thead><tbody>';
  for (const r of rows) {
    const ho = Number(r.handoff_rec) > 0
      ? '<span class="badge amber">Handoff</span>'
      : '<span class="badge green">OK</span>';
    html += '<tr>' +
      '<td class="title-cell"><strong>' + esc(r.project_name) + '</strong> <span style="color:var(--muted)">· ' + esc(r.title) + '</span></td>' +
      '<td class="num">' + fmtInt(r.context_tokens) + '</td>' +
      '<td class="num">' + fmtPct(r.cache_pct) + '</td>' +
      '<td class="num">' + fmtUSD(r.cost_usd) + '</td>' +
      '<td class="num" style="color:var(--green)">' + fmtUSD(r.est_savings_usd) + '</td>' +
      '<td>' + ho + '</td>' +
      '</tr>';
  }
  html += '</tbody></table>';
  el.innerHTML = html;
}

function renderFullSessions() {
  const el = document.getElementById('sessions-wrap');
  if (!lastData) return;
  const q = (document.getElementById('session-search')?.value || '').trim().toLowerCase();
  const hoOnly = document.getElementById('handoff-only')?.checked;
  const rows = (lastData.sessions || []).filter(r => {
    if (hoOnly && Number(r.handoff_rec) <= 0) return false;
    if (!q) return true;
    return String(r.project_name || '').toLowerCase().includes(q) ||
           String(r.title || '').toLowerCase().includes(q) ||
           String(r.provider || '').toLowerCase().includes(q);
  });
  if (!rows.length) {
    el.innerHTML = '<div class="empty">No matching sessions.</div>';
    return;
  }
  let html = '<table><thead><tr>' +
    '<th title="Last event timestamp">Last Seen</th>' +
    '<th title="Coding agent provider">Provider</th>' +
    '<th title="Inferred project repository">Project</th>' +
    '<th title="Redacted session title">Title</th>' +
    '<th class="num" title="Active context window (handoff >= 200k)">Context Tokens</th>' +
    '<th class="num" title="Prompt cache hit ratio (> 70% healthy)">Cache Hit %</th>' +
    '<th class="num" title="Estimated API-equivalent spend">Est. Spend</th>' +
    '<th class="num" title="Counterfactual savings if handed off at 200k">Handoff Savings</th>' +
    '<th title="Deterministic CEL handoff flag">Handoff</th>' +
    '</tr></thead><tbody>';
  for (const r of rows) {
    const ho = Number(r.handoff_rec) > 0
      ? '<span class="badge amber">Advised</span>'
      : '<span class="badge green">Healthy</span>';
    html += '<tr>' +
      '<td class="mono">' + fmtTS(r.updated_at) + '</td>' +
      '<td><span class="badge">' + esc(r.provider) + '</span></td>' +
      '<td><strong>' + esc(r.project_name) + '</strong></td>' +
      '<td class="title-cell">' + esc(r.title) + '</td>' +
      '<td class="num">' + fmtInt(r.context_tokens) + '</td>' +
      '<td class="num">' + fmtPct(r.cache_pct) + '</td>' +
      '<td class="num">' + fmtUSD(r.cost_usd) + '</td>' +
      '<td class="num" style="color:var(--green)">' + fmtUSD(r.est_savings_usd) + '</td>' +
      '<td>' + ho + '</td>' +
      '</tr>';
  }
  html += '</tbody></table>';
  el.innerHTML = html;
}

function renderFinOpsInto(targetId, rows) {
  const el = document.getElementById(targetId);
  if (!rows.length) {
    el.innerHTML = '<div class="empty">No project FinOps totals yet.</div>';
    return;
  }
  const maxCost = Math.max(...rows.map(r => Number(r.total_cost_usd || 0)), 0.01);
  let html = '<div class="bars">';
  for (const r of rows) {
    const cost = Number(r.total_cost_usd || 0);
    const save = Number(r.potential_savings_usd || 0);
    const wCost = Math.min(100, (cost / maxCost) * 100);
    const wSave = Math.min(wCost, (save / maxCost) * 100);
    html += '<div class="bar-row">' +
      '<div class="bar-name" title="' + esc(r.project_name) + '"><strong>' + esc(r.project_name) + '</strong> <span style="color:var(--muted);font-size:11px">(' + fmtInt(r.session_count) + ')</span></div>' +
      '<div class="bar-track"><div class="bar-fill" style="width:' + wCost.toFixed(1) + '%"></div><div class="bar-save" style="width:' + wSave.toFixed(1) + '%"></div></div>' +
      '<div class="num">' + fmtUSD(cost) + ' <span style="color:var(--green);font-size:11px">(-' + fmtUSD(save) + ')</span></div>' +
      '</div>';
  }
  html += '</div>';
  el.innerHTML = html;
}

function renderContextInto(targetId, rows, compact) {
  const el = document.getElementById(targetId);
  if (!rows.length) {
    el.innerHTML = '<div class="empty">No project context audits yet. Pass <code>--projects-dir</code> to <code>quirebook-push</code>.</div>';
    return;
  }
  let html = '<table><thead><tr>' +
    '<th>Project</th>' +
    '<th class="num" title="Estimated fixed tokens loaded every turn (~3.5 chars/token)">Fixed Tok</th>' +
    (compact ? '' : '<th class="num">Bytes</th>') +
    '<th>Budget</th>' +
    (compact ? '' : '<th>Audited Files</th>') +
    '</tr></thead><tbody>';
  for (const r of rows) {
    const warn = Number(r.heavy_warn) > 0
      ? '<span class="badge red">Heavy (&gt; 2.5k)</span>'
      : '<span class="badge green">Lean</span>';
    html += '<tr>' +
      '<td><strong>' + esc(r.project_name) + '</strong></td>' +
      '<td class="num">' + fmtInt(r.fixed_tokens) + '</td>' +
      (compact ? '' : '<td class="num">' + fmtInt(r.fixed_bytes) + '</td>') +
      '<td>' + warn + '</td>' +
      (compact ? '' : '<td class="mono">' + esc(r.files_audited || '\u2014') + '</td>') +
      '</tr>';
  }
  html += '</tbody></table>';
  el.innerHTML = html;
}

function renderAlerts(conflicts, drifts) {
  const el = document.getElementById('alerts-wrap');
  if (!conflicts.length && !drifts.length) {
    el.innerHTML = '<div class="empty">All clear: 0 concurrent file-edit conflicts and 0 schema format drift alerts for your sessions.</div>';
    return;
  }
  let html = '<table><thead><tr><th>Time</th><th>Kind</th><th>Severity</th><th>Target</th><th>Details</th></tr></thead><tbody>';
  for (const c of conflicts) {
    html += '<tr><td class="mono">' + fmtTS(c.detected_at) + '</td><td>File Conflict</td>' +
      '<td><span class="badge ' + (c.severity === 'high' ? 'red' : 'amber') + '">' + esc(c.severity) + '</span></td>' +
      '<td>' + esc(c.project_name) + ' (' + esc(c.overlapping_files) + ')</td><td>' + esc(c.summary) + '</td></tr>';
  }
  for (const d of drifts) {
    html += '<tr><td class="mono">' + fmtTS(d.detected_at) + '</td><td>Format Drift</td>' +
      '<td><span class="badge ' + (d.severity === 'critical' ? 'red' : 'amber') + '">' + esc(d.severity) + '</span></td>' +
      '<td>' + esc(d.provider) + ' (' + esc(d.unknown_types) + ')</td><td>' + esc(d.summary) + '</td></tr>';
  }
  html += '</tbody></table>';
  el.innerHTML = html;
}

loadDashboard();
</script>
</body>
</html>`
