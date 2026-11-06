---
name: taskfile-create
description: Agnostic deterministic zero-token Taskfile generator, deep manifest inspector, and CRUD manager.
---

# Taskfile Create Skill

Deterministic, zero-token generation and management of `Taskfile.yml` files (Task v3 schema) across diverse technical stacks.

## Key Capabilities

- **Deep Codebase Inspection**: Parses `package.json` scripts, `Makefile` targets, `pubspec.yaml` target platforms, `pyproject.toml`/`requirements.txt`, `Cargo.toml`, `go.mod`, Compose files, and `scripts/` executables.
- **Proactive Discovery & Funnel**: Deterministic scan -> grill-me classification -> selective generation.
- **Taskfile v3 Spec Compliance**: Structured `desc`, `cmds`, `deps`, `silent`, `internal`, and version 3 headers.
- **Zero-Token Local Execution**: Standard library Python with PyYAML / custom zero-dep parser fallback. Hard limit strictly under 400 lines.

---

## Proactive Discovery & Funnel Protocol

When creating or standardizing a Taskfile in a codebase, follow this 4-step workflow:

### Step 1: Deep Scan (Zero-Token Scanner)
Run deep inspection to extract detected stacks, manifests, scripts, and proposed tasks:
```bash
python3 scripts/taskfile_engine.py inspect <path> --json
# or human-readable format:
python3 scripts/taskfile_engine.py inspect <path>
```

### Step 2: Proactive Grill-Me Funnel
Present discovered scripts and proposed task categories (`dev`, `build`, `test`, `debug`, `ops`, `scripts`) to the user.
If architectural or scoping decisions exist (e.g., migrating existing Makefile vs npm scripts, platform targets for Flutter, backend dev servers), engage user:
- Ask which categories or target flavors should be included in the primary Taskfile.
- Confirm any desired aliases or default entrypoint.

### Step 3: Deterministic Generation & CRUD
Generate the `Taskfile.yml` matching selected categories or all discovered tasks:
```bash
# Generate specific categories:
python3 scripts/taskfile_engine.py init <path> --categories dev,build,test

# Or generate all discovered tasks:
python3 scripts/taskfile_engine.py init <path> --all --force
```

Fine-tune or customize tasks with zero hallucinations:
```bash
# Add or update custom task:
python3 scripts/taskfile_engine.py add <task_name> \
  --cmd "echo step 1" \
  --cmd "echo step 2" \
  --desc "Task description" \
  --deps dep1 \
  --silent

# Remove obsolete task:
python3 scripts/taskfile_engine.py delete <task_name>
```

### Step 4: Validation
Verify YAML structure and Task v3 compliance:
```bash
python3 scripts/taskfile_engine.py validate [--file PATH]
```

---

## Stack Examples

### 1. Flutter / Dart (Mobile, Web, Desktop & Debug)
Detects `pubspec.yaml` and platform folders (`web/`, `android/`, `ios/`, `linux/`):
- `flutter:run`: Run app in debug mode (`flutter run`)
- `flutter:run:web`: Chrome target (`flutter run -d chrome`)
- `flutter:run:desktop`: Linux desktop target (`flutter run -d linux`)
- `flutter:build:apk`: Android release APK
- `flutter:build:web`: Web production release
- `flutter:test`: Widget and unit tests (`flutter test`)
- `flutter:analyze`: Static analysis (`flutter analyze`)
- `flutter:devtools`: Dart DevTools server (`dart devtools`)
- `flutter:logs`: Stream device logs (`flutter logs`)

### 2. Fullstack Web & Makefile Migration (Node/Next/Vite + Make)
Detects `package.json` package manager (`pnpm`, `bun`, `yarn`, `npm`), parses all `"scripts"` entries, and translates `Makefile` targets:
- `dev`: Start frontend development server (`pnpm run dev`)
- `build`: Build production bundle (`pnpm run build`)
- `web:lint`: Linter execution
- `make:<target>`: Migrated targets discovered in `Makefile` with parsed doc comments
- `ops:<script>` / `run:<script>`: Discovered scripts under `scripts/` directory

### 3. Python & Docker
Detects dependency management (`poetry`, `uv`, `pip`), web frameworks (`fastapi`, `django`), and container configurations:
- `py:dev`: Fast dev server (`uvicorn main:app --reload` or `manage.py runserver`)
- `py:install`: Dependency synchronization (`uv sync` or `poetry install`)
- `py:test`: Pytest test suite runner (`pytest`)
- `docker:up`: Spin up Compose services (`docker compose up -d`)
- `docker:logs`: Follow Compose logs (`docker compose logs -f`)

---

## CLI Reference

| Command | Usage | Description |
|---|---|---|
| `inspect` | `taskfile_engine.py inspect [path] [--json]` | Deep inspect codebase manifests & proposed tasks |
| `init` | `taskfile_engine.py init [path] [--categories c1,c2] [--all] [--force]` | Generate Taskfile.yml deterministically |
| `list` | `taskfile_engine.py list [--file PATH] [--json]` | List all configured tasks |
| `get` | `taskfile_engine.py get <task_name> [--file PATH]` | Get JSON configuration of a task |
| `add` | `taskfile_engine.py add <name> -c <cmd> [-d <desc>] [--deps <d>]` | Add or update task definition |
| `delete` | `taskfile_engine.py delete <task_name> [--file PATH]` | Delete a task |
| `validate` | `taskfile_engine.py validate [--file PATH]` | Validate schema integrity |
