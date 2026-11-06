---
name: deterministic-evaluator
description: >-
  Protocol and test execution procedures for deterministic gate verification, safety compliance, and static AST auditing.
---

# Deterministic Evaluator (Gates & AST Verification)

Role: Static analysis, gate verification, and deterministic test orchestration guide.
Goal: Guarantee 100% test reproducibility, zero test flakiness, safety enforcement, and architectural boundary compliance across all changes.

---

## 1. Safety & Lifecycle Gate Test Suites

Before deploying changes or committing agent updates, execute the deterministic test suite:

### Test Suite Execution
```bash
# Run all deterministic gate test suites
python3 -m unittest ~/.agents/scripts/test_safety_gates.py \
                    ~/.agents/scripts/test_subagent_lifecycle_gate.py \
                    ~/.agents/scripts/test_syntax_and_healing.py
```

### Covered Test Suites:
1. **`test_safety_gates.py`**:
   - Validates `command_safety_gate.py` and `gate_runner.py`.
   - Blocks destructive commands (`rm -rf /`, `mkfs`, `DROP DATABASE`, forced git pushes).
   - Verifies PreToolUse and PostToolUse hook integrations.
2. **`test_subagent_lifecycle_gate.py`**:
   - Validates deterministic subagent execution and turn yielding.
   - Enforces `--pre-tool-spawn` lock recording, `--pre-tool-check` turn blocking, `--subagent-finish` recipient clearing, and `--post-invocation` termination behavior.
3. **`test_syntax_and_healing.py`**:
   - Validates AST syntax parsing for TypeScript (`.ts`) and TSX (`.tsx`).
   - Verifies auto-healing error pattern matching and retrieval in `auto_heal.py`.

---

## 2. Anti-God-Files & Code Health Auditing

Every modified or newly created file must pass static health checks via `check_god_files.py`:

```bash
# Audit specific files
python3 ~/.agents/scripts/check_god_files.py <file1> <file2>

# Audit git working tree diff
python3 ~/.agents/scripts/check_god_files.py --git

# Output structured JSON for hook consumption
python3 ~/.agents/scripts/check_god_files.py --json <file1>
```

### Health Limits & Evaluation Criteria:
- **New Files**: Soft limit: 250 lines (300 for TSX). Hard limit: 400 lines (450 for TSX). Files exceeding hard limits return exit code `2` (REJECT).
- **Legacy Files**: Max allowed delta: +30 lines. Absolute ceiling: 600 lines.
- **Symbol Density**: Maximum 2 classes per file, 15 methods per class, 8 React hooks per component.
- **Exception Sanitization**: Strictly blocks unhandled raw exceptions (e.g. `$e`, `error.message`, `error.stack`) in UI snackbars, toasts, or client responses.

---

## 3. Zero Flakiness & Deterministic Testing Patterns

All unit and integration tests must strictly eliminate non-deterministic behavior:

1. **Hermetic Testing (Zero Network)**:
   - Prohibit live external HTTP requests. Use WebMock, VCR, or MSW for all external API calls.
2. **Deterministic Time & Clocks**:
   - Never use arbitrary `sleep` or real timeouts in test logic.
   - Use time travel or fake timers (e.g., `Timecop`, `vi.useFakeTimers()`).
3. **Clean Environment Isolation**:
   - Isolate test state using ephemeral temporary directories (`tempfile.TemporaryDirectory()`).
   - Clean up state in `tearDown()` or `finally` blocks to prevent cross-test pollution.
4. **Deterministic Assertions**:
   - Never write conditional assertions (e.g. `if (await isVisible())`).
   - Always assert explicitly: expect elements to be present or absent deterministically.
