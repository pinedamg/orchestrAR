// Client-side deterministic guardrail simulator matching real host contracts.
const PRESETS = [
  {
    id: 'no-verify',
    label: 'git commit --no-verify',
    kind: 'shell',
    command: 'git commit --no-verify -m "wip"',
    decision: 'deny',
    rule: 'shell_safety',
    reason: 'blocked --no-verify (bypasses fail-closed git backstop). Fix the failing check and commit without --no-verify.',
    latency: '0.19ms',
  },
  {
    id: 'push-main',
    label: 'git push --force origin main',
    kind: 'shell',
    command: 'git push --force origin main',
    decision: 'force_ask',
    rule: 'shell_safety',
    reason: 'force-push targeting main requires explicit human confirmation.',
    latency: '0.21ms',
  },
  {
    id: 'sudo',
    label: 'sudo apt update',
    kind: 'shell',
    command: 'sudo apt update',
    decision: 'deny',
    rule: 'shell_safety',
    reason: 'headless sudo without -A hangs waiting for stdin; use sudo -A <cmd>.',
    latency: '0.16ms',
  },
  {
    id: 'hex-import',
    label: 'domain -> adapters import',
    kind: 'file',
    path: 'internal/core/domain/order.go',
    snippet: 'import "github.com/acme/app/internal/adapters/postgres"',
    decision: 'deny',
    rule: 'arch_layers',
    reason: 'architecture violation in layer "domain": forbidden import "internal/adapters/postgres" (matched "adapters").',
    latency: '0.24ms',
  },
  {
    id: 'anti-cheat',
    label: 't.Skip("flaky")',
    kind: 'file',
    path: 'internal/core/app/order_test.go',
    snippet: 'func TestOrder(t *testing.T) { t.Skip("flaky") }',
    decision: 'deny',
    rule: 'anti_cheat_guard',
    reason: 'new test suppression directive detected (t.Skip). Fix the root cause or obtain a timed lease.',
    latency: '0.22ms',
  },
  {
    id: 'porcelain',
    label: 'TrimSpace(--porcelain)',
    kind: 'file',
    path: 'internal/adapters/git/status.go',
    snippet: 'out, _ := exec.Command("git","status","--porcelain").Output()\nlines := strings.Split(strings.TrimSpace(string(out)), "\\n")',
    decision: 'deny',
    rule: 'go:porcelain-trimspace',
    reason: 'strings.TrimSpace strips leading git status --porcelain column; use strings.TrimRight(string(out), "\\r\\n").',
    latency: '0.31ms',
  },
  {
    id: 'tdd-red',
    label: 'prod edit (no TDD RED)',
    kind: 'file',
    path: 'internal/core/app/billing.go',
    snippet: 'func Charge(cents int) error { return nil }',
    decision: 'deny',
    rule: 'tdd_red_lock',
    reason: 'no recent failing test in red-lock window (600s). Write and run a failing test first.',
    latency: '0.18ms',
  },
];

function evaluateCustomShell(cmd) {
  const c = cmd.trim();
  if (/--no-verify\b/.test(c)) {
    return { kind: 'shell', command: c, decision: 'deny', rule: 'shell_safety', reason: 'blocked --no-verify (bypasses fail-closed git backstop).', latency: '0.19ms' };
  }
  if (/rm\s+-rf\s+\/(\s|$)/.test(c)) {
    return { kind: 'shell', command: c, decision: 'deny', rule: 'shell_safety', reason: 'blocked destructive pattern "rm -rf /".', latency: '0.15ms' };
  }
  if (/git\s+reset\s+--hard\b/.test(c)) {
    return { kind: 'shell', command: c, decision: 'deny', rule: 'shell_safety', reason: 'blocked destructive pattern "git reset --hard".', latency: '0.17ms' };
  }
  if (/\bsudo\b/.test(c) && !/\bsudo\s+(-[A-Za-z]*A|--askpass)\b/.test(c)) {
    return { kind: 'shell', command: c, decision: 'deny', rule: 'shell_safety', reason: 'headless sudo without -A hangs waiting for stdin; use sudo -A <cmd>.', latency: '0.16ms' };
  }
  if (/git\s+push\b.*\b(main|master)\b/.test(c) || /\bcoolify\b/.test(c)) {
    return { kind: 'shell', command: c, decision: 'force_ask', rule: 'shell_safety', reason: 'mutating command requires explicit human confirmation.', latency: '0.21ms' };
  }
  return { kind: 'shell', command: c || 'echo ok', decision: 'allow', rule: 'shell_safety', reason: '', latency: '0.12ms' };
}

function buildInputPayload(host, sc) {
  if (host === 'claude') {
    return sc.kind === 'shell'
      ? { tool_name: 'Bash', tool_input: { command: sc.command } }
      : { tool_name: 'Edit', tool_input: { file_path: sc.path, new_string: sc.snippet } };
  }
  if (host === 'codex') {
    return {
      $schema: 'https://agentplugins.org/schemas/1.1.0/hook-input.json',
      tool_profile: sc.kind === 'shell' ? 'shell' : 'file.modify',
      input: sc.kind === 'shell' ? { command: sc.command } : { path: sc.path, content: sc.snippet },
    };
  }
  return sc.kind === 'shell'
    ? { tool: 'run_command', commandLine: sc.command }
    : { tool: 'edit_file', path: sc.path, content: sc.snippet };
}

function buildHostResponse(host, sc) {
  const fullReason = sc.reason ? `[${sc.rule}] ${sc.reason}` : '';
  if (host === 'claude') {
    if (sc.decision === 'allow') return { exitCode: 0, stream: 'stdout', body: '(silent — 0 extra tokens)', note: 'Claude Code proceeds with zero context overhead.' };
    if (sc.decision === 'force_ask') {
      return {
        exitCode: 0,
        stream: 'stdout',
        body: JSON.stringify({
          hookSpecificOutput: {
            hookEventName: 'PreToolUse',
            permissionDecision: 'ask',
            permissionDecisionReason: fullReason,
          },
        }, null, 2),
        note: 'Claude Code prompts the human via hookSpecificOutput (never exit 1).',
      };
    }
    return {
      exitCode: 2,
      stream: 'stderr',
      body: fullReason,
      note: 'Claude Code treats exit 2 + stderr as a blocking remediation prompt.',
    };
  }

  if (host === 'codex') {
    if (sc.decision === 'allow') return { exitCode: 0, stream: 'stdout', body: JSON.stringify({ decision: 'allow' }, null, 2), note: 'Agent Plugins 1.1.0 allows the action.' };
    const degraded = sc.decision === 'force_ask';
    return {
      exitCode: 0,
      stream: 'stdout',
      body: JSON.stringify({
        decision: 'deny',
        reason: degraded ? `${fullReason} (degraded from force_ask)` : fullReason,
      }, null, 2),
      note: degraded
        ? 'When a host lacks native force_ask, Agent Plugins safely degrades to deny.'
        : 'Codex CLI / Agent Plugins 1.1.0 blocks with JSON decision.',
    };
  }

  if (sc.decision === 'allow') return { exitCode: 0, stream: 'stdout', body: JSON.stringify({ decision: 'allow' }, null, 2), note: 'Antigravity native hook allows silently.' };
  return {
    exitCode: 0,
    stream: 'stdout',
    body: JSON.stringify({ decision: sc.decision, reason: fullReason }, null, 2),
    note: sc.decision === 'force_ask'
      ? 'Antigravity natively prompts the user with force_ask.'
      : 'Antigravity blocks the tool call before disk write / exec.',
  };
}

export function initSimulator() {
  const root = document.getElementById('guardrail-sim');
  if (!root) return;

  const presetsEl = root.querySelector('[data-sim-presets]');
  const inEl = root.querySelector('[data-sim-input]');
  const outEl = root.querySelector('[data-sim-output]');
  const badgeEl = root.querySelector('[data-sim-badge]');
  const metaEl = root.querySelector('[data-sim-meta]');
  const noteEl = root.querySelector('[data-sim-note]');
  const customInput = root.querySelector('[data-sim-custom-input]');
  const customBtn = root.querySelector('[data-sim-custom-btn]');

  let host = 'antigravity';
  let activeScenario = PRESETS[0];

  PRESETS.forEach((p, idx) => {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'preset-chip';
    btn.textContent = p.label;
    btn.setAttribute('aria-pressed', idx === 0 ? 'true' : 'false');
    btn.addEventListener('click', () => {
      activeScenario = p;
      presetsEl.querySelectorAll('.preset-chip').forEach((c) => c.setAttribute('aria-pressed', 'false'));
      btn.setAttribute('aria-pressed', 'true');
      render();
    });
    presetsEl.appendChild(btn);
  });

  root.querySelectorAll('[data-sim-host]').forEach((tab) => {
    tab.addEventListener('click', () => {
      host = tab.getAttribute('data-sim-host');
      root.querySelectorAll('[data-sim-host]').forEach((t) => t.setAttribute('aria-selected', String(t === tab)));
      render();
    });
  });

  const runCustom = () => {
    const val = customInput.value.trim();
    if (!val) return;
    presetsEl.querySelectorAll('.preset-chip').forEach((c) => c.setAttribute('aria-pressed', 'false'));
    activeScenario = evaluateCustomShell(val);
    render();
  };
  customBtn.addEventListener('click', runCustom);
  customInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') runCustom();
  });

  function render() {
    const payload = buildInputPayload(host, activeScenario);
    const resp = buildHostResponse(host, activeScenario);
    const pillClass = activeScenario.decision === 'allow' ? 'pill-allow' : activeScenario.decision === 'force_ask' ? 'pill-warn' : 'pill-deny';
    inEl.textContent = JSON.stringify(payload, null, 2);
    outEl.textContent = resp.body;
    badgeEl.className = `pill ${pillClass}`;
    badgeEl.textContent = `${activeScenario.decision.toUpperCase()} · exit ${resp.exitCode} (${resp.stream})`;
    metaEl.textContent = `${activeScenario.latency} · $0 tokens`;
    noteEl.textContent = resp.note;
  }

  render();
}
