# EPIC-2 & Slice 1.6: Deterministic Tooling & Promptfoo Evals Contract

## 1. Context & Goals

- **EPIC-2 (Deterministic Tooling)**: Standardizes local and CI verification behind a single `Taskfile.yml` (v3) entrypoint (`task verify`) orchestrating `uv`, `ruff`, AST gates, and `unittest`.
- **Slice 1.6 (Deterministic Promptfoo CI Evals)**: Executes policy and gate regression suites via `promptfoo` using a local Python `exec:` provider with **$0 token cost**, **zero-network hermetic execution**, and **no LLM-as-a-judge**.
- **Constitutional Compliance**:
  - **Law 2 (Anti-God-Files)**: All code modules strictly `< 400` lines (`scripts/promptfoo_provider.py` `< 400L`); this spec strictly `< 250` lines.
  - **Law 7 (Zero-Network Hermetic Verification)**: All `task verify` and `task eval` checks run offline with zero external LLM API keys or network calls.

---

## 2. Architecture & Data Flow Diagrams

### 2.1 `task verify` Pipeline (`flowchart TD`)

```mermaid
flowchart TD
    V["task verify"] --> L["lint"]
    V --> A["ast-gates"]
    V --> T["test"]
    L --> L1["ruff check (if available)"]
    L --> L2["Python AST parse: scripts/*.py, tests/*.py"]
    A --> A1["python3 scripts/check_god_files.py scripts/ tests/"]
    A --> A2["scripts/gate_runner.py"]
    T --> T1["unittest discover -s tests -t ."]
    T --> T2["unittest discover -s scripts -t ."]
```

### 2.2 `task eval` Sequence (`sequenceDiagram`)

```mermaid
sequenceDiagram
    participant Runner as "task eval"
    participant PF as "promptfoo eval -c promptfoo.yaml"
    participant Prov as "exec:python3 scripts/promptfoo_provider.py"
    participant Gates as "subagent_contracts / command_safety_gate / check_god_files"
    participant Assert as "Deterministic Assertions"

    Runner->>PF: Invoke hermetic suite (--no-cache)
    PF->>Prov: Pass argv[1] JSON ({{payload}})
    Prov->>Gates: Dispatch by gate ("contract" | "sanitize" | "command_safety" | "god_file")
    Gates-->>Prov: Return validation / decision / leak status
    Prov-->>PF: Emit JSON stdout
    PF->>Assert: Evaluate is-json, javascript, regex, not-contains
    Assert-->>Runner: Exit 0 (PASS) or non-zero (FAIL)
```

---

## 3. `Taskfile.yml` Contract (Task v3)

- **Environment Resolution**: Prefer `uv run` when `uv` is installed; fall back to `python3` when `uv` or `ruff` is absent locally.
- **Required Tasks**:

| Task | Dependencies / Command | Purpose |
| :--- | :--- | :--- |
| `verify` | `deps: [lint, ast-gates, test]` | Unified pre-commit / CI verification gate |
| `lint` | `ruff check` (if present) + `ast.parse` on `scripts/*.py`, `tests/*.py` | Syntax & static lint check |
| `ast-gates` | `python3 scripts/check_god_files.py scripts/ tests/` | Enforce Law 2 (<400L, AST density) & `gate_runner.py` |
| `test` | `unittest discover -s tests -t .` and `unittest discover -s scripts -t .` | Hermetic offline unit test suite |
| `bench` | `python3 scripts/benchmark_ab_runner.py --iterations 5` | Deterministic A/B harness benchmark |
| `eval` | `promptfoo eval -c promptfoo.yaml --no-cache` | Run 100% deterministic Promptfoo evals |

---

## 4. Promptfoo & Provider Contract

### 4.1 `promptfoo.yaml` Configuration

- **Provider**: `providers: ["exec:python3 scripts/promptfoo_provider.py"]`
- **Prompt Template**: `prompts: ["{{payload}}"]`
- **Assertions**: Strictly deterministic types only:
  - `is-json` (validates structured stdout)
  - `javascript` (exact boolean/field assertions on parsed `JSON.parse(output)`)
  - `regex` (pattern matching on `reason` or `sanitized`)
  - `not-contains` (verifies stripped secrets/protocol tokens)

### 4.2 Provider Input Schema (`argv[1]` JSON)

```json
{
  "gate": "contract | sanitize | command_safety | god_file",
  "role": "string (optional, for gate=contract)",
  "data": "object (optional, for gate=contract)",
  "text": "string (optional, for gate=sanitize)",
  "command": "string (optional, for gate=command_safety)",
  "content": "string (optional, for gate=god_file)",
  "filename": "string (optional, for gate=god_file)"
}
```

### 4.3 Provider Output Schema (`stdout` JSON)

```json
{
  "gate": "string (required)",
  "valid": "boolean (optional, contract gate)",
  "decision": "allow | deny (optional, command_safety gate)",
  "status": "string (optional, god_file gate)",
  "has_leak": "boolean (optional, sanitize gate)",
  "sanitized": "string (optional, sanitize gate)",
  "reason": "string (required, deterministic explanation)"
}
```

- **Module Budget**: `scripts/promptfoo_provider.py` MUST stay `< 400` lines (Law 2) and catch invalid inputs cleanly into structured JSON without raw stack traces (Law 6).

---

## 5. CI Integration (`.github/workflows/ci.yml`)

- **Toolchain Setup**:
  - `arduino/setup-task@v2` (Task v3 runner)
  - `astral-sh/setup-uv@v4` (Python & `uv` environment)
  - `ruff` (static linter)
  - Node.js (`actions/setup-node@v4`) for `npx --yes promptfoo@0.125.1 eval -c promptfoo.yaml --no-cache`
- **Execution**:
  1. Run `task verify`
  2. Run `task eval`
- **Hermetic Guarantee**: Zero `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, or external LLM credentials are configured or required in CI.
