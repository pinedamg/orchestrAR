<div align="center">

<img src="https://capsule-render.vercel.app/api?type=waving&color=gradient&customColorList=0,1&height=200&text=orchestrAR%20v2&fontSize=50&fontAlignY=35&desc=Deterministic%20pre-write%2C%20shell-safety%2C%20and%20TDD%20guardrails%20for%20Google%20Antigravity%20CLI&descAlignY=55&fontColor=ffffff" width="100%" alt="orchestrAR v2" />

<!-- readme-gen:start:badges -->
<p align="center">
  <a href="https://github.com/pinedamg/orchestrAR/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/pinedamg/orchestrAR/ci.yml?style=for-the-badge&logo=githubactions&logoColor=white" alt="CI" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.5-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27.5" /></a>
  <a href="plugin.json"><img src="https://img.shields.io/badge/version-2.0.0-1f6feb?style=for-the-badge" alt="Version 2.0.0" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/pinedamg/orchestrAR?style=for-the-badge" alt="MIT License" /></a>
</p>
<!-- readme-gen:end:badges -->

<!-- readme-gen:start:tech-stack -->
<p align="center">
  <img src="https://skillicons.dev/icons?i=go,py,ruby,ts,bash,githubactions&theme=dark" alt="Tech Stack" />
</p>
<!-- readme-gen:end:tech-stack -->

<!-- readme-gen:start:social -->
<p align="center">
  <img src="https://img.shields.io/github/stars/pinedamg/orchestrAR?style=for-the-badge&logo=github" alt="Stars" />
  <img src="https://img.shields.io/github/forks/pinedamg/orchestrAR?style=for-the-badge" alt="Forks" />
  <img src="https://img.shields.io/github/issues/pinedamg/orchestrAR?style=for-the-badge" alt="Issues" />
  <img src="https://img.shields.io/github/last-commit/pinedamg/orchestrAR?style=for-the-badge" alt="Last Commit" />
</p>
<!-- readme-gen:end:social -->

</div>

> AI coding agents move fast — guardrails should be faster and deterministic. **orchestrAR v2** ships as a single static Go binary (`CGO_ENABLED=0`) that delegates orchestration to native **Google Antigravity CLI `1.6.1+`** while enforcing strict pre-write, shell-safety, anti-cheat, architecture, and TDD rules from [`orchestrar.toml`](orchestrar.toml).

> Legacy Python v1 is preserved untouched on branch `archive/kernel-v1` (tag `v1-archive`).

<img src="https://capsule-render.vercel.app/api?type=rect&color=gradient&customColorList=0,1&height=1" width="100%" alt="" />

## Highlights

<table>
<tr>
<td width="50%" valign="top">

### 🛡️ AST Shell Safety
Parses Bash/POSIX AST via `mvdan.cc/sh/v3` (*fail-closed*). Expands grouped flags, inspects pipes/subshells/redirections, blocks `--no-verify`, foreground dev servers, `sudo` without `-A`, and self-unlocks; gates mutating `coolify` actions behind `force_ask`.

</td>
<td width="50%" valign="top">

### 🔒 Anti-Cheat Guard & Timed Lease
Locks governance configs (`orchestrar.toml`, `hooks.json`, `lefthook.yml`, `.github/workflows/**`) behind a human-only lease (`orchestrar unlock --ttl 15m`), blocks new skip/suppression directives and net assertion drops, and freezes tests in `orchestrar mode fix`.

</td>
</tr>
<tr>
<td width="50%" valign="top">

### 🔴 TDD RED-Lock & Spec Gate
Tracks real test failures via `PostToolUse` (`run_command`) in `$PLUGIN_DATA/state/` and blocks production writes until a verified RED failure exists. Pairs with opt-in `bdd_spec_gate` and Jaccard `semantic_breaker`.

</td>
<td width="50%" valign="top">

### 🏛️ Hexagonal Boundaries & 4 Languages
Enforces `hexagonal`, `clean`, or `custom` import rules plus `line_budget` (`300` Go / `450` TSX / `+30` legacy delta) across **Go**, **Python**, **Ruby**, and **TypeScript/JS** (`gofmt`, `ruff`, `rubocop`, `biome`/`oxlint`, `import-linter`, `packwerk`, `depcruise`).

</td>
</tr>
<tr>
<td width="50%" valign="top">

### 🚦 Adaptive Stop Gate & Backstop
Runs `light` (touched package build/tests) or `medium` (+ `orchestrar check`) checks before the agent stops, capped by `[stop].max_retries`. Pairs with `lefthook.yml` / CI `orchestrar check` as the fail-closed backstop.

</td>
<td width="50%" valign="top">

### 📊 Reports, Plugins & External Protocol
Joins native Antigravity `transcript.jsonl` tokens with `$PLUGIN_DATA/events.jsonl` in `orchestrar report --html`. Includes opt-in **Agent Plugins 1.1.0** (`--format agentplugins`) and JSON-over-stdio external harnesses ([`harness-v1.md`](docs/protocol/harness-v1.md)).

</td>
</tr>
</table>

## Observability Showcase

> *Screenshots below use synthetic demo data (`payments-api`, `checkout-web`, `infra-cli`).*

![orchestrAR Live Governance Web Dashboard](docs/assets/dashboard-overview.png)
*`orchestrar ui` (also embedded as a native Antigravity Sidecar) — real-time SSE KPIs, throughput & latency charts, multi-axis `repo` / `folder` / `session` filtering, and human-readable trace inspection.*

<details>
<summary><strong>More views: Efficacy &amp; Guardrail Liveness · Live Terminal TUI (<code>orchestrar watch</code>)</strong></summary>

### Guardrail Efficacy & Risk Tiers (`orchestrar ui`)
![orchestrAR Efficacy & Guardrail Liveness](docs/assets/dashboard-efficacy.png)

### Live Terminal TUI (`orchestrar watch`)
![orchestrAR Bubble Tea v2 Live TUI](docs/assets/tui-watch.png)

</details>

## Quick Start

**One-command install (recommended):**

```bash
curl -fsSL https://raw.githubusercontent.com/pinedamg/orchestrAR/main/install.sh | sh
```

Verifies SHA-256 against the latest GitHub Release (falling back to `go install` when no release tag exists), extracts the embedded Antigravity plugin + sidecars into `~/.gemini/config/plugins/orchestrar/`, links `~/.local/bin/orchestrar`, and runs `orchestrar health`.

<details>
<summary><strong>Go install / local source</strong></summary>

```bash
go install github.com/pinedamg/orchestrAR/cmd/orchestrar@main && orchestrar install
# Or from a local clone:
task install            # builds bin/orchestrar and runs ./bin/orchestrar install
```

</details>

<details>
<summary><strong>Antigravity CLI validation & local directory install</strong></summary>

```bash
agy plugin validate . --strict
agy plugin validate marketplace.json --strict
./bin/orchestrar install
```

</details>

```bash
orchestrar watch                              # Live Bubble Tea v2 observability TUI
orchestrar ui                                 # Embedded 2026 SSE web dashboard (127.0.0.1:4319)
orchestrar events --repo X --folder Y         # Multi-axis human-readable telemetry feed
orchestrar efficacy                           # Deterministic guardrail efficacy scorecard
orchestrar init --preset hexagonal            # Or: --preset clean|custom|off
orchestrar sync                               # Compile embedded rules into .agents/rules/
orchestrar check                              # Fail-closed check for lefthook / CI
orchestrar report --html report.html          # Token spend + hook gate report
orchestrar unlock --ttl 15m                   # Temporary lease to edit protected configs
orchestrar mode fix                           # Protect tests while fixing production code
```

> Inside Google Antigravity, the bundled **orchestrAR Observability** sidecar (`sidecars/dashboard/sidecar.json`) launches `orchestrar ui` automatically on `ANTIGRAVITY_SIDECAR_WEB_PORT`.

<img src="https://capsule-render.vercel.app/api?type=rect&color=gradient&customColorList=0,1&height=1" width="100%" alt="" />

## Architecture

<!-- readme-gen:start:architecture -->
```mermaid
graph LR
    AGY["🔌 Antigravity Hooks\n(Pre/PostToolUse, Stop)"] --> CLI["⚙️ cmd/orchestrar\n(CLI & Wiring)"]
    LH["🚦 lefthook / CI\n(orchestrar check)"] --> CLI
    CLI --> APP["🧠 internal/core/app\n(Dispatcher)"]
    APP --> HARN["🛡️ Harnesses & StopGate"]
    APP --> LANG["🧩 Language Adapters\n(Go/Py/Rb/TS)"]
    APP --> DATA["📁 $PLUGIN_DATA\n(state/ & events.jsonl)"]
    HARN --> DEC["⚖️ Decision\n(deny > force_ask > warn > allow)"]
    LANG --> DEC
```
<!-- readme-gen:end:architecture -->

**Defense in Depth:** Antigravity user/workspace hooks are synchronous and **fail-open** on errors or timeouts. `orchestrAR` pairs `PreToolUse`/`PostToolUse`/`Stop` hooks with `lefthook.yml` and CI `orchestrar check` as the **fail-closed** backstop (stateless harnesses only).

## Project Structure

<!-- readme-gen:start:tree -->
```text
📦 orchestrAR
├── 📂 cmd/orchestrar/           # CLI subcommands (hook, check, sync, init, unlock, mode, report) & wiring
├── 📂 internal/
│   ├── 📂 core/
│   │   ├── 📂 domain/           # Pure types, events, decision precedence, remediation
│   │   ├── 📂 ports/            # Harness, LanguageAdapter, RuleCompiler, EventSink, StateStore
│   │   └── 📂 app/              # Dispatcher aggregating harnesses, adapters & telemetry
│   └── 📂 adapters/
│       ├── 📂 agentplugins/     # Opt-in Agent Plugins 1.1.0 payload adapter
│       ├── 📂 antigravity/      # Native Antigravity payload & virtual file parser
│       ├── 📂 classifier/       # Optional prefilter/sidecar classifier (off by default)
│       ├── 📂 config/           # TOML loader, defaults, path resolution & validation
│       ├── 📂 harnesses/        # line_budget, shell_safety, anti_cheat, tdd_red_lock, spec, breaker, arch
│       ├── 📂 inspect/          # Read-only status, state, health & metrics inspectors
│       ├── 📂 installer/        # Self-extracting plugin installer & atomic binary linker
│       ├── 📂 languages/        # Go, Python, Ruby, TypeScript/JS adapters + common helpers
│       ├── 📂 report/           # Transcript + hook event Markdown/HTML reporter
│       ├── 📂 rules/            # Embedded semantic rules compiler (.agents/rules/)
│       ├── 📂 state/            # Atomic JSON StateStore under $PLUGIN_DATA/state/
│       ├── 📂 stopgate/         # Adaptive light/medium Stop hook runner
│       ├── 📂 telemetry/        # Append-only JSONL event sink
│       ├── 📂 tui/              # Live Bubble Tea v2 observability TUI
│       └── 📂 webui/            # Embedded 2026 live SSE web dashboard
├── 📂 docs/                     # protocol/harness-v1.md, analysis/, rfcs/
├── 📂 schemas/                  # Taplo-compatible orchestrar.schema.json
├── 📂 sidecars/                 # Native Antigravity Observability web sidecar
├── 📂 skills/spec-tdd-workflow/ # Bundled Spec -> TDD-RED -> Implement -> Verify skill
├── 📂 workflows/                # spec_tdd_loop.py for Antigravity run_workflow
├── 📂 assets/                   # Plugin logo (SVG)
├── 📂 .github/workflows/        # CI (ci.yml) and GoReleaser (release.yml)
├── 📄 bundle.go                 # go:embed plugin bundle for single-binary install
├── 📄 install.sh                # POSIX 1-line installer (SHA-256 + go install fallback)
├── 📄 plugin.json               # Antigravity plugin manifest
├── 📄 marketplace.json          # Antigravity plugin catalog (pinned release SHA-256)
├── 📄 hooks.json                # PreToolUse, PostToolUse & Stop hooks
├── 📄 orchestrar.toml           # Default governance configuration
├── 📄 lefthook.yml              # Local pre-commit & pre-push hooks
├── 📄 Taskfile.yml              # Optional go-task shortcuts
└── 📄 .goreleaser.yaml          # Static CGO_ENABLED=0 release matrix
```
<!-- readme-gen:end:tree -->

## Configuration

All guardrails live in [`orchestrar.toml`](orchestrar.toml), validated by the Taplo-compatible schema [`schemas/orchestrar.schema.json`](schemas/orchestrar.schema.json).

- **Limits & Safety:** `max_file_lines = 300`, `max_tsx_lines = 450`, `legacy_max_delta_lines = 30`, AST deny/force-ask rules.
- **Stateful Harnesses (`hook` mode only):** `tdd.mode = "red-lock"` (bypass: `SKIP_TDD_RED_LOCK=1`), `spec_gate.enabled = false` (bypass: `ORCHESTRAR_SKIP_SPEC=1`), `breaker.enabled = false`.
- **Anti-Cheat & Stop Gate:** `anti_cheat.default_lease_minutes = 15`, `stop.max_retries = 3`, `stop.medium_threshold = 3`.
- **Releases:** Pushing `v2*` tags triggers [`.github/workflows/release.yml`](.github/workflows/release.yml) (GoReleaser v2: `linux`/`darwin`/`windows` × `amd64`/`arm64`).

<img src="https://capsule-render.vercel.app/api?type=rect&color=gradient&customColorList=0,1&height=1" width="100%" alt="" />

## Project Health

<!-- readme-gen:start:health -->
| Category | Status | Score |
|:---------|:------:|------:|
| Tests (40 `*_test.go` files, offline) | `████████████████████` | 100% |
| CI/CD (CI + GoReleaser workflows) | `████████████████████` | 100% |
| Type Safety (Go `1.27.5` + `go vet` + JSON Schema) | `████████████████████` | 100% |
| Documentation (README, CONTRIBUTING, RFC, protocol) | `████████████████░░░░` | 80% |
| Coverage (no coverage reporting configured) | `████████░░░░░░░░░░░░` | 40% |

> **Overall: 84%** — Healthy
<!-- readme-gen:end:health -->

## Documentation & Contributing

- [Contributing Guide](CONTRIBUTING.md) — architecture boundaries, branch strategy, extension guides, PR checklist
- [Harness Protocol v1](docs/protocol/harness-v1.md) — write external harnesses in any language
- [Audit: orchestrAR v1 vs. Antigravity](docs/analysis/antigravity-orchestrator-comparison.md)
- [RFC: orchestrAR v2 Antigravity Plugin](docs/rfcs/2026-12-20-orchestrar-v2-antigravity-plugin.md)
- [Configuration Schema](schemas/orchestrar.schema.json)

## License

Released under the [MIT License](LICENSE) — Copyright (c) 2026 orchestrAR Contributors.

<!-- readme-gen:start:footer -->
<div align="center">

<img src="https://capsule-render.vercel.app/api?type=waving&color=gradient&customColorList=0,1&height=100&section=footer" width="100%" alt="" />

**Built with ❤️ by [Contributors](https://github.com/pinedamg/orchestrAR/graphs/contributors)**

</div>
<!-- readme-gen:end:footer -->
