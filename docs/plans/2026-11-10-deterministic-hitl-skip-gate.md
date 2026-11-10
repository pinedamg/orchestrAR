---
id: deterministic-hitl-skip-gate
title: Deterministic HITL Skip Handling Architecture & Technical Contract
status: pending
---

# Deterministic HITL Skip Handling Architecture & Technical Contract

## 1. Executive Summary & Problem Context

In interactive Antigravity TUI sessions, Human-in-the-Loop (HITL) escalations via `ask_question` allow operators to resolve architectural ambiguities, approve destructive operations, or provide steering. However, two critical vulnerabilities existed:
1. **Uncontrolled Execution on Skip/Cancel**: When an operator skips or cancels an `ask_question` prompt (via Escape key, empty input, or cancellation signal), execution was proceeding unconstrained without recorded intent, potentially executing risky unverified tool steps.
2. **Premature Lock Clearing Bug in [subagent_lifecycle_gate.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/subagent_lifecycle_gate.py#L161)**: Line 161 checked `if now - ts > LOCK_EXPIRY_SECONDS or entry.get("status") == "waiting_hitl":` and prematurely evicted the subagent entry from state, allowing blocked subagents to bypass safety gates immediately.

This architecture introduces deterministic skip detection at the PostToolUse lifecycle boundary, an explicit `hitl_blocked` state in SQLite WAL, zero-token fast-fail enforcement at PreToolUse, and deterministic abort CLI controls.

---

## 2. Architectural Trade-off Analysis

| Criterion | Option A: Monolithic Harness State | Option B: Modular Kernel Helper (`hitl_state.py`) [Selected] |
| :--- | :--- | :--- |
| **Law 2 Compliance (<400L)** | **Breaches Law 2**. [harness_state.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/harness_state.py) is currently at 399 lines. Adding HITL tables and methods breaches the hard boundary. | **Strictly Compliant**. Decomposes HITL logic into [hitl_state.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/hitl_state.py) (~150 lines), matching the established [`agent_span_lifecycle.py`](file:///home/mpineda/Work/projects/orchestrAR/scripts/agent_span_lifecycle.py) modular pattern. |
| **Separation of Concerns** | Conflates general harness state, process tracking, task polling breakers, and HITL lifecycle logic in a single file. | Isolates HITL question records, skip transition logic, and dependency query mechanics into a dedicated domain module. |
| **Extensibility & Reuse** | Harder to test in isolation; any schema tweak risks regression across non-HITL lock tables. | Highly testable hermetically; cleanly imported by [harness_state.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/harness_state.py), CLI managers, and telemetry gates. |
| **Migration Risk** | High risk of God-file sprawl and accidental lock corruption during concurrent state transitions. | Low risk: backward-compatible facade via [harness_state.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/harness_state.py) forwarding calls. |

---

## 3. Detailed Technical Design

### 3.1 SQLite WAL Schema & State Model
Persisted in SQLite database (`.orchestrar_harness.db`) in WAL mode.

```
+------------------------------------------------------------------------------------+
|                                    hitl_questions                                  |
+------------------------------------------------------------------------------------+
| question_id (PK)       : TEXT UUID ("q-[0-9a-f]{8}")                               |
| session_id             : TEXT NOT NULL                                             |
| conversation_id        : TEXT NOT NULL (FK -> subagent_locks.conversation_id)      |
| caller_role            : TEXT NOT NULL DEFAULT 'orchestrar'                        |
| target_subagent_id     : TEXT NULLABLE (FK -> subagent_locks.conversation_id)      |
| question_text          : TEXT NOT NULL                                             |
| options_json           : TEXT NULLABLE                                             |
| status                 : TEXT NOT NULL DEFAULT 'pending'                           |
|                          ('pending' | 'answered' | 'skipped' | 'timeout' | 'aborted')|
| answer_text            : TEXT NULLABLE                                             |
| skip_reason            : TEXT NULLABLE ('user_skipped_tui' | 'empty_response' | ...) |
| created_at             : REAL NOT NULL (Unix epoch)                                |
| resolved_at            : REAL NULLABLE (Unix epoch)                                |
+------------------------------------------------------------------------------------+
```

### 3.2 PostToolUse Hook: Skip Detection & Telemetry
In [tool_telemetry_gate.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/tool_telemetry_gate.py):
- Inspects completed tool executions for `ask_question`.
- Evaluates output payloads: checks for empty answers (`""`, `None`), explicit skip flags (`skipped: true`), non-zero tool exit codes, or user abort signals.
- Updates [hitl_questions](file:///home/mpineda/Work/projects/orchestrAR/docs/contracts/hitl_skip_schema.dbml#L5-L24) record to `status='skipped'`, setting `skip_reason='user_skipped_tui'`.
- Transitions `target_subagent_id` in `subagent_locks` to `status='hitl_blocked'`.
- Updates corresponding span in `agent_spans` to `status='hitl_blocked'`.

### 3.3 PreToolUse Gate: Fast-Fail & Bug Fix
In [subagent_lifecycle_gate.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/subagent_lifecycle_gate.py):
- **Bug Fix**: Remove `or entry.get("status") == "waiting_hitl"` from line 161 eviction branch.
- **Zero-Token Fast-Fail**: Query `subagent_locks` for calling `conversation_id`. If status is `hitl_blocked`, immediately return `{"decision": "deny", "reason": "HITL question skipped by operator. Subagent blocked."}`. No LLM tokens consumed.
- **Subagent Independence**: Verify unblocked sibling subagents (`conversation_id != target_subagent_id`) continue normal execution unimpeded.

### 3.4 Fast Deterministic Abort CLI Controls
Integrated in [harness_state.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/harness_state.py) and exposed via [manage_subagents.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/manage_subagents.py):
- `--abort-subagent <conv_id>`: Marks specified subagent lock as `aborted`, marks pending question as `aborted`, and terminates subagent process/task.
- `--kill-blocked`: Batch transitions all `hitl_blocked` subagents to `aborted` and prunes active processes.
- `--list-blocked`: Lists all blocked subagents and their associated pending/skipped HITL questions.

---

## 4. Implementation Task Plan for `code-engineer`

```mermaid
flowchart TD
    T1["Task 1: Modular hitl_state.py Kernel Helper"] --> T2["Task 2: Integrate harness_state.py & CLI Flags"]
    T2 --> T3["Task 3: PostToolUse Skip Detection Hook"]
    T3 --> T4["Task 4: PreToolUse Gate Fix & Fast-Fail"]
    T4 --> T5["Task 5: Dedicated CLI Runner manage_subagents.py"]
    T5 --> T6["Task 6: Hermetic Test Suite test_hitl_skip_gate.py"]
```

### Task 1: Create `scripts/hitl_state.py` Kernel Helper
- Implement [`HITLStateManager`](file:///home/mpineda/Work/projects/orchestrAR/scripts/hitl_state.py) managing table `hitl_questions`.
- Provide methods: `create_question()`, `resolve_question()`, `skip_question()`, `get_question()`, `list_pending_questions()`, `get_blocked_subagents()`.
- Add lock transition helpers: `mark_subagent_hitl_blocked(conv_id, question_id, reason)`.
- Enforce strict SQLite WAL pragmas (`journal_mode=WAL`, `busy_timeout=5000`). Keep file strictly <200 lines.

### Task 2: Integrate `hitl_state.py` in `scripts/harness_state.py`
- Import [`HITLStateManager`](file:///home/mpineda/Work/projects/orchestrAR/scripts/hitl_state.py) within [harness_state.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/harness_state.py).
- Delegate HITL methods via lightweight facades ensuring [harness_state.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/harness_state.py) stays <= 400 lines (Law 2 budget: max +30 lines on legacy file).
- Expose CLI arguments: `--abort-subagent`, `--kill-blocked`, `--list-blocked`.

### Task 3: Update `scripts/tool_telemetry_gate.py` PostToolUse Hook
- Intercept tool calls where `tool == "ask_question"`.
- Check response output: if empty, skipped, cancelled, or error, invoke `sm.skip_question(question_id, reason)` and `sm.mark_subagent_hitl_blocked(target_subagent_id)`.
- Emit telemetry span status update to `hitl_blocked`.

### Task 4: Fix `scripts/subagent_lifecycle_gate.py` PreToolUse Hook
- Remove premature eviction on line 161 for `waiting_hitl`.
- Add gate check: if `status == "hitl_blocked"`, reject tool execution with zero-token deny response.
- Verify independent subagents with distinct `conversation_id` evaluate to allowed.

### Task 5: Implement `scripts/manage_subagents.py` CLI Utility
- Standalone CLI interface supporting `--list`, `--abort <conv_id>`, `--kill-blocked`, `--unblock <conv_id>`.
- Returns clean machine-readable JSON when invoked with `--json`.
- Enforce file size <200 lines.

### Task 6: Comprehensive Hermetic Test Suite
- Write [tests/test_hitl_skip_gate.py](file:///home/mpineda/Work/projects/orchestrAR/tests/test_hitl_skip_gate.py).
- Verify SQLite WAL creation, skip transition, blocked subagent denial, independent subagent allowance, and CLI abort operations.
- Ensure 100% offline hermetic execution in <1.0s.

---

## 5. Contract & Architecture References

- Schema Definition (DBML): [hitl_skip_schema.dbml](file:///home/mpineda/Work/projects/orchestrAR/docs/contracts/hitl_skip_schema.dbml)
- Technical Contract Specification: [hitl_skip_contract.md](file:///home/mpineda/Work/projects/orchestrAR/docs/contracts/hitl_skip_contract.md)
- SQL DDL Source: [hitl_skip_schema.sql](file:///home/mpineda/Work/projects/orchestrAR/docs/contracts/hitl_skip_schema.sql)
- Subagent Role Contracts: [subagent_contracts.py](file:///home/mpineda/Work/projects/orchestrAR/scripts/subagent_contracts.py)
