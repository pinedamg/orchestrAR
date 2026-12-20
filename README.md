# orchestrAR v2

A thin, configurable, deterministic governance plugin and harness manager for **Google Antigravity CLI `1.6.1+`**, written in Go (`CGO_ENABLED=0`, MIT license).

`orchestrAR v2` delegates orchestration, model pairing, subagents, sandboxing, and interactive grilling to native Antigravity (`Orchestrator`, `invoke_subagent`, `/swarm`, `/boost`, `/teamwork`, `run_workflow`, `/grill-me`, OS Sandbox, `force_ask`). It focuses solely on deterministic pre-write and pre-command guardrails configured via `orchestrar.toml`.

> Legacy Python v1 is preserved untouched on branch `archive/kernel-v1` (tag `v1-archive`).

## Quickstart

```bash
make build              # CGO_ENABLED=0 go build -o bin/orchestrar ./cmd/orchestrar
make test               # go test -count=1 ./...
make lint               # go vet + gofmt
./bin/orchestrar init   # Create starter orchestrar.toml
./bin/orchestrar sync   # Compile enabled rules into .agents/rules/orchestrar-*.md
./bin/orchestrar check  # Fail-closed check for lefthook / CI
```

Install as an Antigravity plugin:

```bash
agy plugin validate . --strict --json
agy plugin install .
```

> **Note:** Until prebuilt binaries ship via GoReleaser, run `make build` before or after installing the plugin so `./bin/orchestrar` (invoked by `hooks.json`) exists.

## What's Included (Walking Skeleton)

- **`line_budget`:** enforces `max_file_lines`, `max_tsx_lines`, and legacy `+delta` vs. `git HEAD`.
- **`shell_safety`:** denies destructive commands, `git commit --no-verify`/`-n`, `core.hooksPath` overrides, foreground dev servers, and `sudo` without `-A`; emits native `force_ask` for irreversible commands (`git push main`, `--force`, `prisma migrate`, `coolify`, `wrangler deploy`).
- **`command` external harness:** executes user-configured scripts/binaries via `Event` JSON (`stdin`) → `Decision` JSON (`stdout`). See [docs/protocol/harness-v1.md](docs/protocol/harness-v1.md).
- **Go adapter (`languages.go`):** wraps `gofmt` (in-memory virtual file via `stdin`), `go vet ./...`, and optional `ast-grep`.
- **Rule compiler (`orchestrar sync`):** embeds and syncs `code-as-recipe`, `solid-dry-kiss`, and `researcher-strict` into `.agents/rules/`.
- **Telemetry:** append-only `$PLUGIN_DATA/events.jsonl` (`ts`, `rule`, `decision`, `reason`, `latency_ms`, `tool_missing`).

## Defense in Depth (Fail-Open Mitigation)

Antigravity user/workspace hooks are synchronous and **fail-open** on errors or timeouts. `orchestrAR` pairs:
1. **`PreToolUse` (`./bin/orchestrar hook --pre`)** for immediate pre-write feedback.
2. **`lefthook.yml` / CI (`./bin/orchestrar check`)** as the **fail-closed** backstop.

## Language Adapter Roadmap

1. **Go** (current — dogfooding this repo)
2. **Python** (`ruff`, `import-linter`, `mutmut`)
3. **Ruby** (`rubocop`, `packwerk`, `mutant`)
4. **TypeScript** (`biome`/`oxlint`, `dependency-cruiser`, `stryker`)

## Docs

- [Harness Protocol v1](docs/protocol/harness-v1.md)
- [Audit: orchestrAR v1 vs. Antigravity](docs/analysis/antigravity-orchestrator-comparison.md)
- [RFC: orchestrAR v2 Antigravity Plugin](docs/rfcs/2026-12-20-orchestrar-v2-antigravity-plugin.md)
- [Contributing](CONTRIBUTING.md)
