package report

import (
	"html/template"
	"io"
)

var reportHTMLTemplate = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>orchestrAR Session Report</title>
  <style>
    :root {
      --bg: #0f172a; --card: #1e293b; --fg: #e2e8f0; --muted: #94a3b8;
      --border: #334155; --accent: #38bdf8; --deny: #f87171; --ask: #fbbf24; --ok: #34d399;
    }
    @media (prefers-color-scheme: light) {
      :root {
        --bg: #f8fafc; --card: #ffffff; --fg: #0f172a; --muted: #475569;
        --border: #cbd5e1; --accent: #0284c7; --deny: #dc2626; --ask: #d97706; --ok: #059669;
      }
    }
    body { font-family: system-ui, -apple-system, sans-serif; background: var(--bg); color: var(--fg); margin: 0; padding: 2rem; line-height: 1.5; }
    main { max-width: 960px; margin: 0 auto; }
    h1, h2 { margin-top: 1.5rem; }
    .meta { color: var(--muted); font-size: 0.9rem; margin-bottom: 1.5rem; }
    .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 1rem; margin-bottom: 1.5rem; }
    .card { background: var(--card); border: 1px solid var(--border); border-radius: 8px; padding: 1rem; }
    .card .label { color: var(--muted); font-size: 0.8rem; text-transform: uppercase; }
    .card .value { font-size: 1.5rem; font-weight: 700; margin-top: 0.25rem; }
    table { width: 100%; border-collapse: collapse; background: var(--card); border: 1px solid var(--border); border-radius: 8px; overflow: hidden; margin-bottom: 1.5rem; }
    th, td { padding: 0.65rem 0.9rem; border-bottom: 1px solid var(--border); text-align: left; }
    th { font-size: 0.85rem; color: var(--muted); }
    td.num, th.num { text-align: right; font-variant-numeric: tabular-nums; }
    .badge { padding: 0.15rem 0.45rem; border-radius: 4px; font-size: 0.8rem; font-weight: 600; }
    .deny { color: var(--deny); } .force_ask { color: var(--ask); } .allow { color: var(--ok); }
    pre { background: var(--card); border: 1px solid var(--border); padding: 1rem; border-radius: 8px; overflow-x: auto; }
  </style>
</head>
<body>
<main>
  <h1>orchestrAR Session Report</h1>
  <div class="meta">Repo: <code>{{.RepoRoot}}</code> · Conversation: <code>{{if .ConversationID}}{{.ConversationID}}{{else}}all{{end}}</code> · Generated: <code>{{.GeneratedAt}}</code></div>

  <section class="grid">
    <div class="card"><div class="label">Total Tokens</div><div class="value">{{.Transcript.TotalTokens}}</div></div>
    <div class="card"><div class="label">Cache Hit</div><div class="value">{{printf "%.1f%%" .Transcript.CacheHitPct}}</div></div>
    <div class="card"><div class="label">Hook Events</div><div class="value">{{.TotalHookEvents}} ({{.DenyCount}} deny / {{.ForceAskCount}} ask)</div></div>
    <div class="card"><div class="label">Hook Latency</div><div class="value">p50 {{printf "%.2f" .P50MS}}ms · p95 {{printf "%.2f" .P95MS}}ms</div></div>
  </section>

  <h2>Token Spend by Model</h2>
  {{if .Transcript.Models}}
  <table>
    <thead><tr><th>Model</th><th class="num">Turns</th><th class="num">Input</th><th class="num">Cache Read</th><th class="num">Output</th><th class="num">Total</th></tr></thead>
    <tbody>
    {{range .Transcript.Models}}
      <tr><td><code>{{.Model}}</code></td><td class="num">{{.Turns}}</td><td class="num">{{.InputTokens}}</td><td class="num">{{.CacheReadTokens}}</td><td class="num">{{.OutputTokens}}</td><td class="num">{{.TotalTokens}}</td></tr>
    {{end}}
    </tbody>
  </table>
  {{else}}<p class="meta">No transcript token entries found.</p>{{end}}

  <h2>Governance Rule Hits</h2>
  {{if .SortedRules}}
  <table>
    <thead><tr><th>Rule</th><th class="num">Hits</th></tr></thead>
    <tbody>
    {{range .SortedRules}}
      <tr><td><code>{{.Rule}}</code></td><td class="num">{{.Count}}</td></tr>
    {{end}}
    </tbody>
  </table>
  {{else}}<p class="meta">No rule hits recorded.</p>{{end}}

  {{if .NotableEvents}}
  <h2>Recent Non-Allow Hits</h2>
  <table>
    <thead><tr><th>Step</th><th>Decision</th><th>Rule</th><th>Reason</th></tr></thead>
    <tbody>
    {{range .NotableEvents}}
      <tr><td class="num">{{.StepIdx}}</td><td><span class="badge {{.Decision}}">{{.Decision}}</span></td><td><code>{{.Rule}}</code></td><td>{{.Reason}}</td></tr>
    {{end}}
    </tbody>
  </table>
  {{end}}

  {{if .QuotaJSON}}
  <h2>Account Quota</h2>
  <pre>{{.QuotaJSON}}</pre>
  {{end}}
</main>
</body>
</html>
`))

// RenderHTML writes a self-contained static HTML report to w.
func RenderHTML(w io.Writer, d ReportData) error {
	return reportHTMLTemplate.Execute(w, d)
}
