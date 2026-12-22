# Contributing to orchestrAR v2

`orchestrAR v2` is intentionally small, fast, and strict about boundaries. Every Go file stays under **300 lines**.

## Architecture

- `internal/core/domain/` — pure types and decision precedence (`deny > force_ask > warn > allow`).
- `internal/core/ports/` — small interfaces (`Harness`, `LanguageAdapter`, `RuleCompiler`, `EventSink`, `StateStore`).
- `internal/core/app/` — dispatcher aggregating harnesses, language adapters, and hook telemetry.
- `internal/adapters/` — Antigravity payload/virtual file parser, TOML config loader, atomic JSON `StateStore`, built-in harnesses, language adapters, embedded rules, JSONL telemetry sink, and read-only inspectors.

## Adding a Harness

1. Implement `ports.Harness` (`Name`, `Supports`, `Evaluate`) in `internal/adapters/harnesses/`.
2. Write unit tests first (no network, no host mutation; use `t.TempDir()` for state).
3. Register it in `buildDispatcher` (`cmd/orchestrar/wiring.go`).
4. Stateful harnesses must only evaluate in `domain.ModeHook` so offline `check`/CI never depends on session state.

For third-party harnesses without modifying Go code, implement the [Harness Protocol v1](docs/protocol/harness-v1.md) and add an entry under `[[harnesses.external]]` in `orchestrar.toml`.

## Adding a LanguageAdapter

1. Implement `ports.LanguageAdapter` (`Name`, `Detect`, `PreWrite`, `ArchCheck`, `TestCommand`) under `internal/adapters/languages/<lang>/`, reusing helpers in `internal/adapters/languages/common/`.
2. In `hook` mode, missing optional binaries must return `allow` with `ToolMissing` set. In `check` mode, fail when the tool is in `required_tools`.
3. Current built-in adapters: **Go, Python, Ruby, TypeScript/JS**. Register new adapters in `cmd/orchestrar/wiring.go` and `internal/adapters/inspect/helpers.go`.

## Checks Before PR

```bash
go test -count=1 ./...        # or: task test
go vet ./...                  # or: task lint
CGO_ENABLED=0 go build -o bin/orchestrar ./cmd/orchestrar
./bin/orchestrar check cmd internal
```

(`go-task` via `Taskfile.yml` is optional; CI runs plain `go` commands directly.)
