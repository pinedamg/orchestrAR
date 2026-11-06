# taskfile-create

Deterministic, zero-token Taskfile v3 generator, deep manifest inspector, and CRUD tool for multi-stack codebases.

## Features

- **Deep Manifest Inspection**: Scans `package.json`, `Makefile`, `pubspec.yaml`, `pyproject.toml`, `requirements.txt`, `Cargo.toml`, `go.mod`, Docker/Compose files, and `scripts/` executables.
- **Proactive Funnel Protocol**: Deep scan -> Grill-me categorization -> Selective deterministic generation -> Validation.
- **Zero-token CLI engine**: Executes deterministically via Python standard library + PyYAML (with built-in fallback parser). Hard limit < 400 lines.
- **Taskfile v3 Spec Compliance**: Produces standard Taskfile schema with `desc`, `summary`, `cmds`, `deps`, `internal`, and `silent` options.
- **CRUD & Lifecycle Operations**: `inspect`, `init`, `list`, `get`, `add`, `delete`, and `validate`.

## Quick Start

```bash
# 1. Deep inspect codebase
python3 skills/taskfile-create/scripts/taskfile_engine.py inspect . --json

# 2. Initialize Taskfile with specific categories or all
python3 skills/taskfile-create/scripts/taskfile_engine.py init . --categories dev,build,test

# 3. List and validate
python3 skills/taskfile-create/scripts/taskfile_engine.py list
python3 skills/taskfile-create/scripts/taskfile_engine.py validate
```
