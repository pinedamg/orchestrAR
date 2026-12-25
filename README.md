# orchestrAR v2

[![CI](https://github.com/pinedamg/orchestrAR/actions/workflows/ci.yml/badge.svg)](https://github.com/pinedamg/orchestrAR/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.27.5-00ADD8?logo=go)](go.mod)
[![Version](https://img.shields.io/badge/version-2.0.0-blue)](plugin.json)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

A thin, configurable, deterministic governance plugin and harness manager for **Google Antigravity CLI `1.6.1+`**, written in Go (`CGO_ENABLED=0`, MIT license).

`orchestrAR v2` delegates orchestration, model pairing, subagents, sandboxing, and interactive grilling to native Antigravity (`Orchestrator`, `invoke_subagent`, `/swarm`, `/boost`, `/teamwork`, `run_workflow`, `/grill-me`, OS Sandbox, `force_ask`). It focuses solely on deterministic pre-write, pre-command, post-test, and stop guardrails configured via [`orchestrar.toml`](orchestrar.toml).

> Legacy Python v1 is preserved untouched on branch `archive/kernel-v1` (tag `v1-archive`).

## Technology Stack

- **Core:** Go `1.27.5` (`CGO_ENABLED=0` static binaries, no external runtime)
- **Go Dependencies:**
  - `github.com/pelletier/go-toml/v2 v2.4.3` — TOML configuration parsing
  - `mvdan.cc/sh/v3 v3.15.0` — Bash/POSIX AST parsing for `shell_safety`
- **Runtime & Integrations:**
  - Google Antigravity CLI `1.6.1+` (`PreToolUse`, `PostToolUse`, `Stop` hooks)
  - Agent Plugins `1.1.0` opt-in adapter (`--format agentplugins`)
  - Python 3 (`workflows/spec_tdd_loop.py` for native `run_workflow`)
- **Tooling & CI/CD:**
  - [`go-task`](https://taskfile.dev/) ([`Taskfile.yml`](Taskfile.yml), optional; all commands also run with plain `go`)
  - `lefthook` ([`lefthook.yml`](lefthook.yml)) for local git hooks
  - GoReleaser v2 ([`.goreleaser.yaml`](.goreleaser.yaml)) for cross-platform bundles
  - GitHub Actions ([`ci.yml`](.github/workflows/ci.yml), [`release.yml`](.github/workflows/release.yml))
  - Taplo-compatible JSON Schema ([`schemas/orchestrar.schema.json`](schemas/orchestrar.schema.json))
- **Optional Language Tools:**
  - **Go:** `gofmt`, `go vet`
  - **Python:** `ruff`, `import-linter`
  - **Ruby:** `ruby -c`, `rubocop`, `packwerk`
  - **TypeScript/JS:** `biome` or `oxlint` (`linter = "auto"`), `depcruise`
  - **Cross-language:** optional `ast-grep`

## Project Architecture

`orchestrAR v2` follows a strict **Hexagonal (Ports & Adapters)** architecture:

- `internal/core/domain/` — pure domain types and decision precedence (`deny > force_ask > warn > allow`).
- `internal/core/ports/` — small interfaces (`Harness`, `LanguageAdapter`, `RuleCompiler`, `EventSink`, `StateStore`).
- `internal/core/app/` — dispatcher aggregating harnesses, language adapters, and hook telemetry.
- `internal/adapters/` — Antigravity payload and virtual-file parsing, `agentplugins` adapter, TOML config loader/validator, atomic JSON `StateStore`, built-in harnesses, language adapters, stop gate, rule compiler, JSONL telemetry sink, read-only inspector, and HTML/Markdown report generator.

```mermaid
flowchart LR
    AGY["Antigravity Hooks\n(Pre/PostToolUse, Stop)"] --> CLI["cmd/orchestrar\n(CLI & Wiring)"]
    LH["lefthook / CI\n(orchestrar check)"] --> CLI
    CLI --> APP["internal/core/app\n(Dispatcher)"]
    APP --> HARN["internal/adapters/harnesses\n& stopgate"]
    APP --> LANG["internal/adapters/languages\n(go/py/rb/ts)"]
    APP --> STATE["$PLUGIN_DATA\n(state/ & events.jsonl)"]
    HARN --> DEC["Decision\n(deny > force_ask > warn > allow)"]
    LANG --> DEC
```

### Defense in Depth (Fail-Open Mitigation)

Antigravity user/workspace hooks are synchronous and **fail-open** on errors or timeouts. `orchestrAR` pairs:
1. **`PreToolUse` / `PostToolUse` / `Stop`** (`./bin/orchestrar hook --pre|--post-test|--stop`) for immediate feedback and state tracking.
2. **`lefthook.yml` / CI (`./bin/orchestrar check`)** as the **fail-closed** backstop (stateless harnesses only; `tdd_red_lock`, `bdd_spec_gate`, and `semantic_breaker` never block CI).

## Getting Started

### Prerequisites

- Go `1.27.5+`
- Google Antigravity CLI `1.6.1+` (for plugin installation and hook execution)
- Optional: [`go-task`](https://taskfile.dev/), `lefthook`, and language linters (`ruff`, `rubocop`, `biome`/`oxlint`)

### Build & Install

```bash
# Build static binary (CGO_ENABLED=0)
task build              # or: CGO_ENABLED=0 go build -o bin/orchestrar ./cmd/orchestrar

# Install/refresh Antigravity plugin + global CLI (~/.local/bin/orchestrar)
task install            # or: task refresh
task doctor             # Full diagnostics: plugin validate, PATH, health, status, state, metrics
```

> Until prebuilt binaries ship via GoReleaser, run `task install` (or `task refresh`) after pulling updates so `~/.gemini/config/plugins/orchestrar/` and `~/.local/bin/orchestrar` stay in sync.

### Quickstart Commands

```bash
./bin/orchestrar init --preset hexagonal     # Or: --preset clean|custom|off
./bin/orchestrar sync                         # Compile enabled rules into .agents/rules/orchestrar-*.md
./bin/orchestrar check                        # Fail-closed check for lefthook / CI
./bin/orchestrar report --html report.html    # Native transcript token spend + hook gate report
./bin/orchestrar status                       # Plugin install state, config, and active harnesses
./bin/orchestrar state                        # Live TDD RED-Lock, anti-cheat policy, breaker state
./bin/orchestrar health                       # Check manifest, PATH tools, PLUGIN_DATA, events.jsonl
./bin/orchestrar metrics                      # Summarize hook decisions and latency percentiles
./bin/orchestrar unlock --ttl 15m             # Human-only lease to edit protected governance files
./bin/orchestrar mode fix                     # Make tests read-only while fixing production code
```

Configuration lives in [`orchestrar.toml`](orchestrar.toml) with autocompletion and validation via [`schemas/orchestrar.schema.json`](schemas/orchestrar.schema.json).

## Project Structure

```text
.
├── cmd/orchestrar/          # CLI subcommands (hook, check, sync, init, unlock, mode, inspect, report) & wiring
├── internal/
│   ├── core/
│   │   ├── domain/          # Pure types, events, decisions, remediation helpers
│   │   ├── ports/           # Interfaces: Harness, LanguageAdapter, RuleCompiler, EventSink, StateStore
│   │   └── app/             # Dispatcher orchestrating harnesses, adapters, and telemetry
│   └── adapters/
│       ├── agentplugins/    # Opt-in Agent Plugins 1.1.0 hook payload adapter
│       ├── antigravity/     # Native Antigravity payload & virtual file parser
│       ├── classifier/      # Optional prefilter/sidecar classifier (disabled by default)
│       ├── config/          # TOML loader, defaults, path resolution, validation
│       ├── harnesses/       # Built-in deterministic & stateful harnesses
│       ├── inspect/         # Read-only status, state, health, metrics inspectors
│       ├── languages/       # Go, Python, Ruby, TypeScript/JS adapters + common helpers
│       ├── report/          # Transcript + hook event Markdown/HTML reporter
│       ├── rules/           # Embedded semantic rules compiler (.agents/rules/)
│       ├── state/           # Atomic JSON StateStore under $PLUGIN_DATA/state/
│       ├── stopgate/        # Adaptive light/medium Stop hook runner
│       └── telemetry/       # Append-only JSONL event sink
├── docs/
│   ├── analysis/            # Antigravity hook contract & v1 comparison audits
│   ├── protocol/            # External Harness Protocol v1 spec
│   └── rfcs/                # Architecture RFCs
├── schemas/                 # Taplo-compatible orchestrar.schema.json
├── skills/spec-tdd-workflow/# Bundled Spec -> TDD-RED -> Implement -> Verify skill
├── workflows/               # spec_tdd_loop.py for Antigravity run_workflow
├── assets/                  # Plugin logo (SVG)
├── .github/workflows/       # CI and GoReleaser release pipelines
├── plugin.json              # Antigravity plugin manifest
├── hooks.json               # PreToolUse, PostToolUse, and Stop hook definitions
├── orchestrar.toml          # Default governance configuration
├── lefthook.yml             # Local pre-commit and pre-push hook config
├── Taskfile.yml             # Optional go-task developer shortcuts
└── .goreleaser.yaml         # Cross-platform build & archive config
```

## Key Features

- **`line_budget`:** enforces `max_file_lines` (`300`), `max_tsx_lines` (`450`), and legacy `+delta` (`30`) vs. `git HEAD`.
- **`shell_safety` (AST `mvdan.cc/sh/v3`, *fail-closed*):** parses Bash/POSIX AST (expanding grouped flags, inspecting pipes/subshells/substitutions and redirections), denies `--no-verify`, foreground dev servers, `sudo` without `-A`, and self-unlock attempts; distinguishes read-only vs. mutating `coolify` actions (`force_ask`).
- **`anti_cheat_guard` (default on):** locks governance configs (`orchestrar.toml`, `.agents/hooks.json`, `hooks.json`, `lefthook.yml`, `.github/workflows/**`) behind a human-only timed lease (`orchestrar unlock --ttl 15m`), blocks new skip/suppression directives and net assertion drops in `normal` mode, and protects tests in `orchestrar mode fix`.
- **`stop_gate` (adaptive `Stop` hook):** runs `light` (touched package build/tests) or `medium` (+ `orchestrar check` on >3 files, import diffs, or contract paths) checks before the agent stops, capped by `[stop].max_retries` (default `3`).
- **`tdd_red_lock` (default `mode = "red-lock"`):** tracks real test failures via `PostToolUse` (`run_command`) in `$PLUGIN_DATA/state/` and blocks production writes until a failing test (RED) is recorded. Bypass with `SKIP_TDD_RED_LOCK=1` or `mode = "off"`.
- **`bdd_spec_gate` (opt-in):** requires a Markdown spec in `docs/specs/` or `docs/plans/` with `## Use Cases` and `## Acceptance Criteria` before creating new production files (`ORCHESTRAR_SKIP_SPEC=1` to bypass).
- **`semantic_breaker` (opt-in):** detects stagnant similar actions against unchanged `git status` digests using Jaccard k-shingles.
- **`arch_layers` (`[architecture]`):** deterministic import boundary enforcement for `hexagonal`, `clean`, and `custom` layer rules across Go, Python, Ruby, and TypeScript/JS.
- **`command` external harness:** invokes user-configured scripts/binaries via `Event` JSON (`stdin`) → `Decision` JSON (`stdout`). See [docs/protocol/harness-v1.md](docs/protocol/harness-v1.md).
- **Agent Plugins `1.1.0` adapter:** opt-in `--format agentplugins` on `hook --pre` / `hook --stop` for portable `tool_profile` and `continuation_active` payloads.
- **Language adapters (`[languages.*]`):** Go (`gofmt`, `go vet`), Python (`ruff`, `import-linter`), Ruby (`ruby -c`, `rubocop`, `packwerk`), and TypeScript/JS (`biome`/`oxlint`, `depcruise`), plus optional `ast-grep`.
- **Rule compiler (`orchestrar sync`):** embeds and syncs `code-as-recipe`, `solid-dry-kiss`, and `researcher-strict` into `.agents/rules/`.
- **Observability & Reports:** append-only `$PLUGIN_DATA/events.jsonl`, `status`/`state`/`health`/`metrics`, and `orchestrar report [--conversation <id>] [--html <path>] [--quota]`.
- **Spec-Driven TDD Workflow:** bundled [`spec-tdd-workflow`](skills/spec-tdd-workflow/SKILL.md) skill + [`workflows/spec_tdd_loop.py`](workflows/spec_tdd_loop.py).
- **Cross-Platform Releases:** `.goreleaser.yaml` + `release.yml` build static `CGO_ENABLED=0` bundles (`linux`/`darwin`/`windows` × `amd64`/`arm64`) on `v2*` tags.

## Development Workflow

- **Branches & Releases:**
  - Active CI branches: `main` and `v2`.
  - Release tags matching `v2*` trigger GoReleaser via [`.github/workflows/release.yml`](.github/workflows/release.yml).
  - Legacy Python v1 is archived on branch `archive/kernel-v1` (tag `v1-archive`).
- **Local Git Hooks ([`lefthook.yml`](lefthook.yml)):**
  - `pre-commit`: runs `./bin/orchestrar check {staged_files}`.
  - `pre-push`: runs `./bin/orchestrar check ./...` and `go test -count=1 ./...`.
- **CI Pipeline ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)):** runs `go test -count=1 ./...`, `go vet ./...`, static `CGO_ENABLED=0` build, and dogfood `./bin/orchestrar check ./...`.
- **Controlled Dev Overrides:** `orchestrar unlock --ttl 15m` for protected governance files, `orchestrar mode fix|normal` for test immutability, and `SKIP_TDD_RED_LOCK=1` / `ORCHESTRAR_SKIP_SPEC=1` env escapes for pure refactors.

## Coding Standards

- **File size budget:** every Go file stays under **300 lines** (`max_tsx_lines = 450` for TSX; legacy files capped at `+30` lines delta vs. `git HEAD`).
- **Architecture boundaries:** `internal/core/` contains zero adapter imports; dependencies point inward to `domain` and `ports`.
- **Formatting & static analysis:** enforce `gofmt -l cmd internal` and `go vet ./...`; keep builds static (`CGO_ENABLED=0`).
- **Safety & anti-cheat hygiene:** no `--no-verify`, no foreground dev servers, `sudo -A` required when elevating, no new skip/suppression directives or net test assertion drops.

## Testing

```bash
go test -count=1 ./...        # or: task test (offline, no host mutation, uses t.TempDir())
go vet ./... && gofmt -l cmd internal   # or: task lint
./bin/orchestrar check ./...  # or: task check (fail-closed dogfood check)
task bench-hook               # Measure 5-run subprocess latency of hook --pre
```

- All unit tests run offline with no network access and isolated temp directories (`t.TempDir()`).
- In hook mode, `tdd_red_lock` enforces a verified failing test (RED) recorded via `PostToolUse` before allowing production writes in repos with existing tests.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for full guidelines. Key extension points and code exemplars:

- **Built-in Harness:** implement `ports.Harness` (`Name`, `Supports`, `Evaluate`) in `internal/adapters/harnesses/` (see `line_budget.go`, `shell_safety.go`, `tdd_red_lock.go`), write unit tests first, and register in `buildDispatcher` (`cmd/orchestrar/wiring.go`). Stateful harnesses must only evaluate in `domain.ModeHook`.
- **External Harness (no Go changes):** follow [docs/protocol/harness-v1.md](docs/protocol/harness-v1.md) and declare under `[[harnesses.external]]` in `orchestrar.toml`.
- **Language Adapter:** implement `ports.LanguageAdapter` (`Name`, `Detect`, `PreWrite`, `ArchCheck`, `TestCommand`) under `internal/adapters/languages/<lang>/` reusing `internal/adapters/languages/common/`, then register in `cmd/orchestrar/wiring.go` and `internal/adapters/inspect/helpers.go`. Missing optional binaries in `hook` mode must return `allow` with `ToolMissing` set.

Before opening a PR:

```bash
go test -count=1 ./...
go vet ./...
CGO_ENABLED=0 go build -o bin/orchestrar ./cmd/orchestrar
./bin/orchestrar check cmd internal
```

## Documentation

- [Harness Protocol v1](docs/protocol/harness-v1.md)
- [Audit: orchestrAR v1 vs. Antigravity](docs/analysis/antigravity-orchestrator-comparison.md)
- [RFC: orchestrAR v2 Antigravity Plugin](docs/rfcs/2026-12-20-orchestrar-v2-antigravity-plugin.md)
- [Configuration Schema](schemas/orchestrar.schema.json)
- [Contributing](CONTRIBUTING.md)

## License

Released under the [MIT License](LICENSE) — Copyright (c) 2026 orchestrAR Contributors.
