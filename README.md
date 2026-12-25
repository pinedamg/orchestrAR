# orchestrAR v2

A thin, configurable, deterministic governance plugin and harness manager for **Google Antigravity CLI `1.6.1+`**, written in Go (`CGO_ENABLED=0`, MIT license).

`orchestrAR v2` delegates orchestration, model pairing, subagents, sandboxing, and interactive grilling to native Antigravity (`Orchestrator`, `invoke_subagent`, `/swarm`, `/boost`, `/teamwork`, `run_workflow`, `/grill-me`, OS Sandbox, `force_ask`). It focuses solely on deterministic pre-write and pre-command guardrails configured via `orchestrar.toml`.

> Legacy Python v1 is preserved untouched on branch `archive/kernel-v1` (tag `v1-archive`).

## Quickstart

`Taskfile.yml` provides convenient shortcuts via [`go-task`](https://taskfile.dev/) (optional for OSS contributors; every command also runs with plain `go`):

```bash
task build              # or: CGO_ENABLED=0 go build -o bin/orchestrar ./cmd/orchestrar
task test               # or: go test -count=1 ./...
task lint               # or: go vet ./... && gofmt -l cmd internal
./bin/orchestrar init --preset hexagonal   # Or: --preset clean|custom|off
./bin/orchestrar sync                       # Compile enabled rules into .agents/rules/orchestrar-*.md
./bin/orchestrar check                      # Fail-closed check for lefthook / CI
./bin/orchestrar report --html report.html  # Native transcript token spend + hook gate report
```

Install or refresh as an Antigravity plugin + global `orchestrar` CLI (`~/.local/bin/orchestrar`):

```bash
task install            # Builds bin/orchestrar, installs/syncs plugin + schemas, links ~/.local/bin/orchestrar
task doctor             # Full diagnostics: plugin validate, PATH check, health, status, state, metrics
```

> **Note:** Until prebuilt binaries ship via GoReleaser, run `task install` (or `task refresh`) after pulling updates so `~/.gemini/config/plugins/orchestrar/` and `~/.local/bin/orchestrar` stay in sync.

## What's Included

- **`line_budget`:** enforces `max_file_lines`, `max_tsx_lines`, and legacy `+delta` vs. `git HEAD`.
- **`shell_safety` (AST `mvdan.cc/sh/v3`, *fail-closed*):** parses Bash/POSIX AST (expanding grouped flags like `-uf`/`-nm`, inspecting pipes/subshells/substitutions and sensitive redirections), denies `--no-verify`, foreground dev servers, `sudo` without `-A`, and unconditional `orchestrar unlock`/`mode` self-unlock attempts; differentiates read-only `coolify` inspection from mutating `coolify` actions (`force_ask`).
- **`anti_cheat_guard` (enabled by default):** locks governance configs (`orchestrar.toml`, `.agents/hooks.json`, `hooks.json`, `lefthook.yml`, `.github/workflows/**`) behind a human-only timed lease (`orchestrar unlock --ttl 15m`), blocks new skip/suppression directives and net assertion drops in `normal` mode, and makes tests read-only in `orchestrar mode fix`.
- **`stop_gate` (adaptive `Stop` hook):** runs `light` (touched package build/tests) or `medium` (+ `orchestrar check` on >3 files, import diffs, or contract paths) checks before the agent stops, capping retries via `[stop].max_retries` (`0..10`, default `3`).
- **`Agent Plugins 1.1.0` adapter:** opt-in `--format agentplugins` on `hook --pre` / `hook --stop` supporting portable `tool_profile` (`file.modify`, `shell`, etc.) and `continuation_active` without changing `internal/core/`.
- **JSON Schema (Taplo-compatible):** [schemas/orchestrar.schema.json](schemas/orchestrar.schema.json) for autocompletion and editor validation.
- **`tdd_red_lock` (enabled by default: `mode = "red-lock"`):** tracks real test failures via `PostToolUse` (`run_command`) in `$PLUGIN_DATA/state/` and blocks production writes in repos with existing tests until a failing test (RED) is recorded. Set `SKIP_TDD_RED_LOCK=1` for pure refactors or `mode = "off"` to disable.
- **`bdd_spec_gate` (opt-in):** requires a Markdown spec under `docs/specs/` or `docs/plans/` with `## Use Cases` and `## Acceptance Criteria` before creating new production files (`ORCHESTRAR_SKIP_SPEC=1` to bypass).
- **`semantic_breaker` (opt-in, zero-cost when off):** detects stagnant similar actions against unchanged `git status` digests using Jaccard k-shingles.
- **`command` external harness:** executes user-configured scripts/binaries via `Event` JSON (`stdin`) → `Decision` JSON (`stdout`). See [docs/protocol/harness-v1.md](docs/protocol/harness-v1.md).
- **`arch_layers` (`[architecture]`):** deterministic import boundary enforcement supporting `hexagonal`, `clean`, and `custom` layer rules across Go, Python, Ruby, and TypeScript/JS.
- **Language adapters (`[languages.*]`):**
  - **Go (`go`):** `gofmt` (in-memory virtual file via `stdin`), `go vet ./...` (`check` mode only), optional `ast-grep`.
  - **Python (`python`):** `ruff check` (`--stdin-filename`), `import-linter` (`ArchCheck` when configured), optional `ast-grep`.
  - **Ruby (`ruby`):** `ruby -c -` syntax check, `rubocop --stdin` (`warn` in hooks, `deny` in `check`), `packwerk check` (`ArchCheck`), optional `ast-grep`.
  - **TypeScript/JS (`typescript`):** `biome` (via `--stdin-file-path`) or `oxlint` fallback (`linter = "auto"`), `depcruise` (`ArchCheck` when `.dependency-cruiser.*` exists), optional `ast-grep`.
- **Rule compiler (`orchestrar sync`):** embeds and syncs `code-as-recipe`, `solid-dry-kiss`, and `researcher-strict` into `.agents/rules/`.
- **Inspection & Observability:** append-only `$PLUGIN_DATA/events.jsonl`, read-only `orchestrar status`, `state`, `health`, `metrics`, and `orchestrar report [--conversation <id>] [--html <path>] [--quota]` (joining Antigravity's native `transcript.jsonl` token counters + hook events without a duplicate DB).
- **Spec-Driven TDD Workflow:** bundled `spec-tdd-workflow` skill + `workflows/spec_tdd_loop.py` orchestrating `Spec -> TDD-RED -> Implement -> Verify` via Antigravity `run_workflow`.
- **Cross-Platform Releases:** `.goreleaser.yaml` + `.github/workflows/release.yml` build static `CGO_ENABLED=0` bundles (`linux`/`darwin`/`windows` × `amd64`/`arm64`) on `v2*` tags.

## Defense in Depth (Fail-Open Mitigation)

Antigravity user/workspace hooks are synchronous and **fail-open** on errors or timeouts. `orchestrAR` pairs:
1. **`PreToolUse` / `PostToolUse`** (`./bin/orchestrar hook --pre` / `--post-test`) for immediate feedback and state tracking.
2. **`lefthook.yml` / CI (`./bin/orchestrar check`)** as the **fail-closed** backstop (stateless harnesses only; `tdd_red_lock`, `bdd_spec_gate`, and `semantic_breaker` never block CI).

## Status & Roadmap

- **Phase 1–3 Complete:** Go core (`CGO_ENABLED=0`), stateful harnesses (`tdd_red_lock`, `bdd_spec_gate`, `semantic_breaker`), `arch_layers`, Go/Python/Ruby/TypeScript adapters, `orchestrar report` (Markdown + HTML), `spec-tdd-workflow` skill, plugin icon, and GoReleaser matrix.
- **Optional Future:** mutation testing runners in CI (`mutmut` / `gremlins` / `stryker`).

## Docs

- [Harness Protocol v1](docs/protocol/harness-v1.md)
- [Audit: orchestrAR v1 vs. Antigravity](docs/analysis/antigravity-orchestrator-comparison.md)
- [RFC: orchestrAR v2 Antigravity Plugin](docs/rfcs/2026-12-20-orchestrar-v2-antigravity-plugin.md)
- [Contributing](CONTRIBUTING.md)
