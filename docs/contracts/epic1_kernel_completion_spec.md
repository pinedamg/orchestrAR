# EPIC-1: Kernel Completion, Fast-Path CLI, Strict Gates & Visibility Spec

**Status:** Implemented | **Laws:** 1 (Single TUI), 2 (<250L spec / <400L code), 3 (Safety), 7 (Hermetic)

## 1. Architecture & Data Flow
```mermaid
flowchart TD
    In["CLI / User Input (orchestrar)"] --> FP["fast_path_gateway.match_fast_path"]
    FP -- "Matched (0 tokens)" --> Safe{"!<cmd> rule?"}
    Safe -- "Yes" --> CSG["command_safety_gate.classify_and_check_command"]
    CSG -- "Allow" --> Exec["subprocess.run(shlex.split, shell=False)"]
    CSG -- "Deny" --> Deny["Exit non-zero, zero exec"]
    Safe -- "No (agents/status/tasks/help)" --> Out["Deterministic stdout + Exit 0"]
    FP -- "Unmatched (Agentic)" --> Grill["grill_me_gate.check_grill_me_gate"]
    Grill -- "score >= 0.60 & unresolved & !autonomous" --> BlockG["Deny: Clarification Required"]
    Grill -- "Resolved / Clear / Autonomous" --> AST["Incremental AST & RED-Lock Gate"]
    AST -- "Violation / No RED Test" --> BlockA["Deny: Fix AST / Run RED Test"]
    AST -- "Pass" --> Tick["visibility_ticker (SQLite WAL Telemetry)"]
```

```mermaid
sequenceDiagram
    participant CLI as orchestrar_cli
    participant GG as grill_me_gate
    participant GR as gate_runner (AST + RED-Lock)
    participant DB as SQLite WAL (harness / telemetry)
    participant VT as visibility_ticker

    CLI->>GG: check_grill_me_gate(payload, mode)
    GG->>DB: SELECT * FROM grill_me_resolutions WHERE prompt_hash=?
    alt Ambiguous (score >= 0.60) and unresolved and interactive
        GG-->>CLI: {decision: "deny", score, reasons}
    else Clear or resolved or autonomous
        GG-->>CLI: {decision: "allow"}
        CLI->>GR: PreToolUse edit/write check (scripts/*.py, src/*)
        GR->>DB: verify_recent_test_execution (risk_tier='test' / tdd_state)
        alt Missing RED test & SKIP_TDD_RED_LOCK!=1
            GR-->>CLI: {decision: "deny", reason: "RED-Lock active"}
        else RED verified & AST clean
            GR-->>CLI: {decision: "allow"}
            VT->>DB: Poll agent_spans + tool_executions
            VT-->>CLI: "\r\x1b[2K[STAGE] | [AGENT] | [FILE] | [ELAPSED]"
        end
    end
```

## 2. Zero-Dep Kernel & `[evals]` Extra (`pyproject.toml`)
- Keep `[project] dependencies = []` (core runtime remains 100% Python stdlib, Law 7).
- Add `[project.optional-dependencies]`:
  `evals = ["pydantic>=2.0", "inspect-ai", "deepeval", "ragas>=0.4"]`
- Add `[project.scripts]`:
  `orchestrar = "scripts.orchestrar_cli:main"`

## 3. Slice 1.1: Fast-Path Gateway & Root CLI (<400L each)
- **Modules:** `scripts/fast_path_gateway.py`, `scripts/orchestrar_cli.py`
- **Signature:** `match_fast_path(user_input: str, db_path: Path | str | None = None) -> dict`
  - Returns: `{"matched": bool, "rule": str, "exit_code": int, "output": str, "tokens_used": 0}`.
- **Built-in Deterministic Rules (`tokens_used == 0`):**
  1. `list agents` / `agents`: reads `ALLOWED_SPAWNS`, `RUNTIME_PROVISIONED_AGENTS`, `MODEL_ROUTING_CONFIG` from `subagent_contracts`.
  2. `help` / `?`: prints fast-path and CLI command reference.
  3. `!<cmd>`: validates `cmd` via `command_safety_gate.classify_and_check_command(cmd)` before executing `subprocess.run(shlex.split(cmd), shell=False)`. Unsafe/denied commands return non-zero `exit_code` without execution.
  4. `task --list` / `tasks`: runs `task --list` or parses `Taskfile.yml` fallback if `task` binary is absent.
  5. `status` / `/status`: reads `HarnessStateManager(db_path).get_live_dashboard_state()`.
- **CLI Entry (`orchestrar_cli.py`):** Routes direct prompts through `match_fast_path`, exposes `--status`, `--ticker`, `--replay`, `--autonomous`, and exits `0` on fast-path success.

## 4. Slice 1.2: `product-lead` Schema, Strict Stdlib & Pydantic v2 Mirror
- **`scripts/subagent_contracts.py`:**
  - Add to `L1_SCHEMAS`:
    `"product-lead": ["prd_path", "requirements_summary", "open_questions", "acceptance_criteria", "status"]`
  - Add to `L1_SCHEMA_TYPES`:
    `"product-lead": {"prd_path": str, "requirements_summary": str, "open_questions": list, "acceptance_criteria": list, "status": str}`
  - Harden `validate_contract_payload(role, msg_data)`:
    - Require non-empty stripped strings for required `str` text fields.
    - Validate `list[str]` item types for string list fields (`contract_files`, `modified_files`, `acceptance_criteria`, `open_questions`, `mandatory_conditions`, `risk_mitigations`).
    - Enforce `0.0 <= float(score) <= 10.0` for `risk-evaluator` numeric scores (`roi_score`, `ux_score`, `scalability_score`).
    - Enforce valid `status` enum (`"ok"`, `"completed"`, `"done"`, `"pass"`, `"passed"`, `"fail"`, `"failed"`, `"blocked"`, `"needs_clarification"`, `"escalation_required"`).
- **`scripts/pydantic_contracts.py` (<400L):**
  - Guarded by `importlib.util.find_spec("pydantic")`; exports `HAS_PYDANTIC: bool`.
  - Mirrors `LEAF_SCHEMAS` and `L1_SCHEMAS` using `BaseModel`, `ConfigDict(extra="forbid")`, and `Field(...)` bounds.
  - Exposes `validate_with_pydantic(role: str, data: dict) -> dict` (`model_validate()`) and `export_json_schemas() -> dict[str, dict]` calling `Model.model_json_schema()`.

## 5. Slice 1.3: Incremental Strict AST Gates & PreToolUse RED-Lock
- **Targets:** `scripts/check_god_files.py`, `scripts/code_quality_gate.py`, `scripts/gate_runner.py`
- **Incremental Activation:** Strict mode activates ONLY when `is_new_file` (`existing_lines == 0` / target path absent on disk) OR `os.environ.get("STRICT_AST_GATES") == "1"` (preserving legacy files under +30L delta rule).
- **Strict Enforcement Rules:**
  - Functions `> 25` lines escalate from soft warning to hard `REJECT` / `deny`.
  - Bare `except:` (`ast.ExceptHandler.type is None`) and silent catch-all (`except Exception: pass`) are hard-blocked.
- **PreToolUse TDD RED-Lock:**
  - Editing/creating production code (`scripts/*.py`, `src/*`, excluding `tests/*`, `docs/*`) requires a recent `RED` test failure or active `test` invocation in `HarnessStateManager` (`tool_invocations` with `risk_tier='test'` or `tdd_state` via `verify_recent_test_execution` / `tdd_red_lock`), unless `SKIP_TDD_RED_LOCK=1`.

## 6. Slice 1.4: Visibility Ticker (`scripts/visibility_ticker.py`, <400L)
- **Format:** Single-line ANSI ticker `\r\x1b[2K[STAGE] | [AGENT] | [FILE] | [ELAPSED]` on TTY; newline plain-text fallback when non-TTY (`not sys.stdout.isatty()`).
- **Data Sources:** SQLite WAL tables in `HarnessTelemetryManager` (`harness_telemetry.db`: `tool_executions`, `circuit_breaker_events`) and `HarnessStateManager` (`harness.db` / `.orchestrar_harness.db`: `agent_spans`, `tool_invocations`).
- **API & CLI:**
  - `format_ticker_line(event: dict) -> str`
  - `replay_session(session_id: str, db_path: Path | str | None = None) -> list[dict]`
  - Flags: `--once`, `--watch`, `--replay`, `--session-id <id>`, `--json`.

## 7. Slice 1.5: Grill-Me Ambiguity Gate (`scripts/grill_me_gate.py`, <400L)
- **`score_ambiguity(prompt: str, context: dict | None = None) -> dict`:**
  - Pure-Python heuristic returning `{"score": float, "ambiguous": bool, "reasons": list[str]}` (`score` in `0.0..1.0`, `ambiguous = score >= 0.60`).
  - Evaluates: vague verbs (`improve`, `fix`, `handle`, `make better`), missing target file/module paths, missing acceptance criteria/assertions, and short/underspecified prompts (`< 60` chars or `< 8` words).
- **`check_grill_me_gate(payload: dict, mode: str = "interactive") -> dict`:**
  - PreToolUse gate blocking `docs/plans/*.md` writes, production code writes, or `code-engineer` spawns when `score >= 0.60` and no resolution exists in SQLite WAL `grill_me_resolutions`, unless `mode == "autonomous"` or `ORCHESTRAR_MODE=autonomous` (`--autonomous`).
- **SQLite WAL DDL (`grill_me_resolutions` in `HarnessStateManager`):**
```sql
CREATE TABLE IF NOT EXISTS grill_me_resolutions (
    resolution_id TEXT PRIMARY KEY,
    prompt_hash TEXT NOT NULL,
    session_id TEXT NOT NULL,
    ambiguity_score REAL NOT NULL,
    answers_json TEXT NOT NULL,
    resolved_by TEXT NOT NULL DEFAULT 'user',
    created_at REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_grill_me_prompt ON grill_me_resolutions (prompt_hash, created_at);
```

## 8. Plan SSoT & Tooling Alignment (EPIC-2/6)
- Remove `docs/plans/` from `.gitignore` and `lefthook.yml` `forbid-internal-docs` regex (retaining `docs/internal/`, `docs/private/`, `memory/backups/`, `run/`, `.*scratch.*`, `.*\.plan\.md$`).
- Update `lefthook.yml` `pre-commit` / `pre-push` commands to invoke `task verify` with `make` fallback.
- Update `tests/test_oss_release_polish.py` boundary assertions so committed `docs/plans/*.md` are valid public SSoT.
