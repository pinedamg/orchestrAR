(() => {
  const state = { snap: null, es: null, activeView: 'overview', filters: { provider: '', repo: '', folder: '', session: '', decision: '', rule: '', q: '' } };
  const $ = (id) => document.getElementById(id);
  const esc = (v) => String(v ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const decIcon = { allow: '✓', warn: '⚠', force_ask: '?', deny: '✕' };
  const stIcon = { ACTIVE: '●', GUARDING: '◐', SILENT: '○', DEGRADED: '▲' };
  const provMap = { antigravity: 'AGY', claude: 'CLD', codex: 'CDX', agentplugins: 'AP' };
  const provLabel = (p) => provMap[p] || (p ? p.slice(0, 3).toUpperCase() : 'AGY');
  const provBadge = (p) => `<span class="p-badge p-${esc(p || 'antigravity')}">${esc(provLabel(p))}</span>`;

  function queryString() {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(state.filters)) {
      if (v) p.set(k, v);
    }
    return p.toString();
  }

  function connectStream() {
    if (state.es) state.es.close();
    const qs = queryString();
    const url = '/api/stream' + (qs ? '?' + qs : '');
    const es = new EventSource(url);
    state.es = es;
    const pill = $('live-pill');
    es.onopen = () => { pill.className = 'status-pill status-live'; pill.textContent = '● LIVE'; };
    es.onerror = () => { pill.className = 'status-pill status-offline'; pill.textContent = '○ Reconnecting'; };
    es.addEventListener('snapshot', (ev) => {
      try { state.snap = JSON.parse(ev.data); render(); } catch { /* ignore malformed frame */ }
    });
  }

  function syncSelect(id, options, current, allLabel) {
    const sel = $(id);
    const sig = JSON.stringify([allLabel, ...options]);
    if (sel.dataset.sig !== sig) {
      sel.dataset.sig = sig;
      sel.innerHTML = `<option value="">${esc(allLabel)}</option>` + options.map((o) => `<option value="${esc(o)}">${esc(o)}</option>`).join('');
    }
    sel.value = current;
  }

  function syncSessionSelect(id, opts, fallbackIds, current, allLabel) {
    const sel = $(id);
    const items = (opts && opts.length)
      ? opts.map((o) => `<option value="${esc(o.id)}">${esc(o.label)}${o.provider ? ' · ' + esc(o.provider) : ''}</option>`)
      : (fallbackIds || []).map((v) => `<option value="${esc(v)}">${esc(v)}</option>`);
    const sig = JSON.stringify([allLabel, ...items]);
    if (sel.dataset.sig !== sig) {
      sel.dataset.sig = sig;
      sel.innerHTML = `<option value="">${esc(allLabel)}</option>` + items.join('');
    }
    sel.value = current;
  }

  function render() {
    const s = state.snap;
    if (!s) return;
    const eff = s.efficacy;
    const lease = s.policy.unlock_remaining_s > 0 ? `unlock ${s.policy.unlock_remaining_s}s` : 'locked';
    $('policy-pill').textContent = `Policy: ${s.policy.mode} (${lease})`;
    $('tdd-pill').textContent = `TDD: ${s.policy.tdd_status}`;
    $('match-count').textContent = `${eff.total_events} / ${s.total_all} events`;

    syncSelect('f-provider', s.facets.providers || [], state.filters.provider, 'All providers');
    syncSelect('f-repo', s.facets.repos || [], state.filters.repo, 'All repos');
    syncSelect('f-folder', s.facets.folders || [], state.filters.folder, 'All folders');
    syncSessionSelect('f-session', s.facets.session_options, s.facets.sessions, state.filters.session, 'All sessions');
    $('f-decision').value = state.filters.decision;
    syncSelect('f-rule', s.facets.rules || [], state.filters.rule, 'All guardrails');

    const hits = eff.deny_count + eff.force_ask_count + eff.warn_count;
    const kpis = [
      ['Events', eff.total_events, `${eff.allow_count} allow`],
      ['Interventions', hits, `${eff.deny_count} deny · ${eff.force_ask_count} ask · ${eff.warn_count} warn`],
      ['Recovery Rate', `${eff.recovery_rate_pct.toFixed(1)}%`, `${eff.recovered_count}/${eff.deny_episodes} resolved`],
      ['Hard Saves (P0/P1)', `${eff.p0_security_saves}/${eff.p1_correctness_saves}`, `${eff.p2_hygiene_hits} hygiene nits`],
      ['Friction Loops', `${eff.friction_rate_pct.toFixed(1)}%`, `${eff.loop_count} loops · ${eff.override_count} overrides`],
      ['Latency p50 / p95', `${eff.p50_ms.toFixed(2)}ms`, `p95 ${eff.p95_ms.toFixed(2)}ms`],
    ];
    $('kpi-grid').innerHTML = kpis.map(([l, v, sub]) => `<div class="kpi-wrap"><div class="kpi-card"><span class="kpi-label">${esc(l)}</span><span class="kpi-value">${esc(v)}</span><span class="kpi-sub">${esc(sub)}</span></div></div>`).join('');

    $('tier-grid').innerHTML = [
      ['P0 · Security & Anti-Cheat', eff.p0_security_saves, 'shell_safety, anti_cheat_guard'],
      ['P1 · Correctness & Architecture', eff.p1_correctness_saves, 'arch_layers, tdd_red_lock, stop_gate'],
      ['P2 · Hygiene & Formatting', eff.p2_hygiene_hits, 'line_budget, go:gofmt, linters'],
    ].map(([t, n, d]) => `<div class="kpi-card"><span class="kpi-label">${esc(t)}</span><span class="kpi-value">${esc(n)}</span><span class="kpi-sub">${esc(d)}</span></div>`).join('');

    renderLiveness('overview-liveness', (eff.liveness || []).slice(0, 6), false);
    renderLiveness('full-liveness', eff.liveness || [], true);
    renderEvents('overview-events', (s.events || []).slice(0, 8), false);
    renderEvents('full-feed', s.events || [], true);
    renderBuckets('bucket-provider', eff.by_provider || [], 'provider');
    renderBuckets('bucket-repo', eff.by_repo || [], 'repo');
    renderBuckets('bucket-folder', eff.by_folder || [], 'folder');
    renderBuckets('bucket-session', eff.by_session || [], 'session');
    drawCharts();
  }

  function renderLiveness(id, rows, full) {
    const tbody = $(id).querySelector('tbody');
    const cols = full ? 6 : 5;
    tbody.innerHTML = rows.map((h) => {
      const rate = full ? `<td class="num">${h.hit_rate_pct.toFixed(1)}%</td>` : '';
      return `<tr><td class="mono">${esc(h.name)}</td><td><span class="badge b-${esc(h.status)}">${stIcon[h.status] || '○'} ${esc(h.status)}</span></td><td class="num">${h.evaluated}</td><td class="num">${h.hits}</td>${rate}<td class="num">${h.p50_us}</td></tr>`;
    }).join('') || `<tr><td colspan="${cols}" class="muted">No guardrail activity yet.</td></tr>`;
  }

  function renderEvents(id, rows, full) {
    const tbody = $(id).querySelector('tbody');
    const cols = full ? 5 : 4;
    tbody.innerHTML = rows.map((e, idx) => {
      const sesLbl = esc(e.session_label || e.session_short);
      const sesHtml = `<span title="${esc(e.conversation_id)}">${sesLbl}</span>`;
      const loc = `${provBadge(e.provider)} ${esc(e.repo_short)} · ${esc(e.folder || '.')} · ${sesHtml}`;
      const lat = full ? `<td class="num mono">${e.latency_ms.toFixed(2)}ms</td>` : '';
      return `<tr class="clickable" data-idx="${idx}" tabindex="0"><td class="mono">${esc(e.short_ts)}</td><td><span class="badge b-${esc(e.decision)}">${decIcon[e.decision] || '·'} ${esc(e.decision.toUpperCase())}</span></td><td class="mono">${loc}</td><td>${esc(e.summary)}</td>${lat}</tr>`;
    }).join('') || `<tr><td colspan="${cols}" class="muted">No matching events.</td></tr>`;
    tbody.querySelectorAll('tr.clickable').forEach((tr) => {
      const open = () => openEventDialog(rows[Number(tr.dataset.idx)]);
      tr.addEventListener('click', open);
      tr.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); open(); } });
    });
  }

  function renderBuckets(id, rows, axis) {
    const tbody = $(id).querySelector('tbody');
    tbody.innerHTML = rows.map((b) => {
      const label = axis === 'session' ? (b.label || b.key) : b.key;
      const cell = axis === 'provider' ? `${provBadge(b.key)} ${esc(b.key)}` : `<span title="${esc(b.key)}">${esc(label)}</span>`;
      const clickable = b.key && b.key !== 'unknown';
      const attrs = clickable ? `class="clickable" data-key="${esc(b.key)}" tabindex="0"` : '';
      return `<tr ${attrs}><td class="mono">${cell}</td><td class="num">${b.total}</td><td class="num">${b.deny}</td><td class="num">${b.force_ask}</td><td class="num">${b.warn}</td></tr>`;
    }).join('') || `<tr><td colspan="5" class="muted">No entries.</td></tr>`;
    tbody.querySelectorAll('tr.clickable').forEach((tr) => {
      const apply = () => {
        state.filters[axis] = tr.dataset.key;
        connectStream();
        switchView('feed');
      };
      tr.addEventListener('click', apply);
      tr.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); apply(); } });
    });
  }

  function openEventDialog(e) {
    if (!e) return;
    const maxUS = Math.max(1, ...((e.eval || []).map((x) => x.us || 0)));
    const wf = (e.eval || []).map((x) => `<div class="wf-row"><span class="mono">${esc(x.h)}</span><div class="wf-track"><div class="wf-bar ${esc(x.d)}" style="width:${Math.max(4, Math.round((x.us / maxUS) * 100))}%"></div></div><span class="mono">${x.us} µs</span></div>`).join('');
    $('dialog-body').innerHTML = `
      <p><strong>${esc(e.summary)}</strong></p>
      <div class="meta-grid">
        <div class="meta-item"><span>Decision</span>${esc(e.decision.toUpperCase())}</div>
        <div class="meta-item"><span>Provider</span>${provBadge(e.provider)} ${esc(e.provider || 'antigravity')}</div>
        <div class="meta-item"><span>Repo / Folder</span><span class="mono">${esc(e.repo_short)} / ${esc(e.folder || '.')}</span></div>
        <div class="meta-item"><span>Session / Step</span>${e.session_title ? `<strong>${esc(e.session_title)}</strong> ` : ''}<span class="mono">${esc(e.conversation_id || '-')} (#${e.step_idx})</span></div>
        <div class="meta-item"><span>Latency / Hook</span><span class="mono">${e.latency_ms.toFixed(3)}ms · ${esc(e.hook_kind)}</span></div>
      </div>
      ${e.target ? `<div class="meta-item"><span>Target</span><span class="mono">${esc(e.target)}</span></div>` : ''}
      ${e.reason ? `<div class="callout"><strong>Reason &amp; Remediation:</strong> ${esc(e.reason)}</div>` : ''}
      ${wf ? `<h3>Guardrail Evaluation Timing</h3>${wf}` : ''}`;
    $('event-dialog').showModal();
  }

  function drawCharts() {
    if (!state.snap || state.activeView !== 'overview' || !window.OrchestrARCharts) return;
    window.OrchestrARCharts.drawThroughput($('chart-throughput'), state.snap.series);
    window.OrchestrARCharts.drawLatency($('chart-latency'), state.snap.series);
  }

  function switchView(view) {
    const update = () => {
      state.activeView = view;
      document.querySelectorAll('.tab-btn').forEach((b) => {
        const on = b.dataset.view === view;
        b.classList.toggle('active', on);
        b.setAttribute('aria-selected', String(on));
      });
      document.querySelectorAll('.view').forEach((sec) => { sec.hidden = sec.id !== `view-${view}`; });
      drawCharts();
    };
    const focusHeading = () => $(`heading-${view}`)?.focus();
    if (!document.startViewTransition) { update(); focusHeading(); return; }
    document.startViewTransition(update).finished.finally(focusHeading);
  }

  document.querySelectorAll('.tab-btn').forEach((b) => b.addEventListener('click', () => switchView(b.dataset.view)));
  ['provider', 'repo', 'folder', 'session', 'decision', 'rule'].forEach((k) => {
    $(`f-${k}`).addEventListener('change', (ev) => { state.filters[k] = ev.target.value; connectStream(); });
  });
  let searchTimer;
  $('f-search').addEventListener('input', (ev) => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => { state.filters.q = ev.target.value; connectStream(); }, 180);
  });
  $('f-reset').addEventListener('click', () => {
    state.filters = { provider: '', repo: '', folder: '', session: '', decision: '', rule: '', q: '' };
    $('f-decision').value = '';
    $('f-search').value = '';
    connectStream();
  });
  $('theme-select').addEventListener('change', (ev) => {
    const v = ev.target.value;
    if (v === 'system') delete document.documentElement.dataset.theme;
    else document.documentElement.dataset.theme = v;
    drawCharts();
  });

  // Fallback light-dismiss for browsers without <dialog closedby="any"> (per modern-web-guidance).
  const dialog = $('event-dialog');
  if (!('closedBy' in HTMLDialogElement.prototype)) {
    const outside = (e) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    let downOut = false;
    dialog.addEventListener('pointerdown', (e) => { downOut = outside(e); });
    dialog.addEventListener('pointerup', (e) => { if (downOut && outside(e)) dialog.close(); });
  }

  window.addEventListener('resize', drawCharts);
  connectStream();
})();
