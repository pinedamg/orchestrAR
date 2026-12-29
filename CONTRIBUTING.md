# Contributing to orchestrAR v2

`orchestrAR v2` is intentionally small, fast, and strict about boundaries. Every Go file stays under **300 lines**.

## Getting Started

```bash
git clone https://github.com/pinedamg/orchestrAR.git
cd orchestrAR
go test -count=1 ./...        # or: task test
CGO_ENABLED=0 go build -o bin/orchestrar ./cmd/orchestrar   # or: task build
```

[`go-task`](https://taskfile.dev/) (`Taskfile.yml`) is optional; CI runs plain `go` commands directly.

## Architecture & Boundaries

- `internal/core/domain/` — pure types and decision precedence (`deny > force_ask > warn > allow`).
- `internal/core/ports/` — small interfaces (`Harness`, `LanguageAdapter`, `RuleCompiler`, `EventSink`, `StateStore`).
- `internal/core/app/` — dispatcher aggregating harnesses, language adapters, and hook telemetry.
- `internal/adapters/` — Antigravity payload/virtual-file parser, `agentplugins` adapter, TOML config loader, atomic JSON `StateStore`, built-in harnesses, language adapters, stop gate, rule compiler, JSONL telemetry sink, inspectors, `installer/`, `tui/`, `webui/`, and report generator.

`internal/core/` must never import from `internal/adapters/`.

## Branch Strategy

- **`main` / `v2`** — active branches validated by [`.github/workflows/ci.yml`](.github/workflows/ci.yml).
- **`v2*` tags** — trigger cross-platform GoReleaser builds via [`.github/workflows/release.yml`](.github/workflows/release.yml).
- **`archive/kernel-v1` (tag `v1-archive`)** — frozen legacy Python v1.

## Code Style & Extension Points

- Format with `gofmt` and verify with `go vet ./...`.
- Keep builds static (`CGO_ENABLED=0`).
- Respect `line_budget` (`300` lines Go, `450` TSX, `+30` legacy delta) and anti-cheat rules (no new skip/suppression directives or net assertion drops).

### Adding a Built-in Harness

1. Implement `ports.Harness` (`Name`, `Supports`, `Evaluate`) in `internal/adapters/harnesses/`.
2. Write unit tests first (offline, no host mutation; use `t.TempDir()` for state).
3. Register it in `buildDispatcher` (`cmd/orchestrar/wiring.go`).
4. Stateful harnesses must only evaluate in `domain.ModeHook` so offline `check`/CI never depends on session state.

### Adding an External Harness (No Go Changes)

Implement the [Harness Protocol v1](docs/protocol/harness-v1.md) (`Event` JSON on `stdin` → `Decision` JSON on `stdout`) and declare it under `[[harnesses.external]]` in `orchestrar.toml`.

### Adding a Language Adapter

1. Implement `ports.LanguageAdapter` (`Name`, `Detect`, `PreWrite`, `ArchCheck`, `TestCommand`) under `internal/adapters/languages/<lang>/`, reusing helpers in `internal/adapters/languages/common/`.
2. In `hook` mode, missing optional binaries must return `allow` with `ToolMissing` set. In `check` mode, fail when the tool is in `required_tools`.
3. Current built-in adapters: **Go, Python, Ruby, TypeScript/JS**. Register new adapters in `cmd/orchestrar/wiring.go` and `internal/adapters/inspect/helpers.go`.

## Testing

```bash
go test -count=1 ./...        # Full offline unit test suite (40 *_test.go files)
task bench-hook               # 5-run subprocess latency benchmark for hook --pre
```

## PR Checklist

Local hooks (`lefthook.yml`) enforce these on commit/push; run them before opening a PR:

```bash
go test -count=1 ./...
go vet ./...
gofmt -l cmd internal
CGO_ENABLED=0 go build -o bin/orchestrar ./cmd/orchestrar
./bin/orchestrar check cmd internal
```
