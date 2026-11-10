# Technical Contract: HITL Skip Handling & Telemetry Lifecycle

Defines the runtime contract, state transitions, SQLite WAL schemas, and deterministic enforcement hooks for handling Human-in-the-Loop (HITL) prompt skips within `orchestrAR`.

---

## 1. Sequence Flow: TUI Skip Detection and Zero-Token Fast-Fail

```mermaid
sequenceDiagram
    autonumber
    actor User as Operator (TUI)
    participant L0 as orchestrar (L0)
    participant Pre as PreToolUse Gate
    participant DB as SQLite WAL (harness_state)
    participant Post as PostToolUse Telemetry
    participant SubA as Subagent A (Blocked)
    participant SubB as Subagent B (Independent)

    SubA->>L0: send_message(status="escalation_required", question="...")
    L0->>Pre: ask_question(question="...", options=[...])
    Pre->>DB: INSERT hitl_questions (status='pending') & UPDATE subagent_locks (SubA='waiting_hitl')
    Pre-->>L0: {"decision": "allow"}
    L0->>User: Display question in TUI prompt
    User-->>L0: [ESC / SKIP / Empty Enter]
    L0->>Post: Tool result {"status": "skipped", "skipped": true}
    Post->>DB: UPDATE hitl_questions (status='skipped', skip_reason='user_skipped_tui')
    Post->>DB: UPDATE subagent_locks SET status='hitl_blocked' WHERE conv_id=SubA
    Post->>DB: UPDATE agent_spans SET status='hitl_blocked' WHERE span_id=SubA
    Post-->>L0: {"status": "processed", "detected_event": "hitl_skipped"}

    rect rgb(255, 230, 230)
    Note over SubA,Pre: Blocked subagent tool attempt ($0 token cost, <5ms)
    SubA->>Pre: write_file(path="docs/spec.md")
    Pre->>DB: SELECT status FROM subagent_locks WHERE conv_id=SubA
    DB-->>Pre: status='hitl_blocked'
    Pre-->>SubA: {"decision": "deny", "reason": "HITL question skipped by operator. Subagent blocked."}
    end

    rect rgb(230, 255, 230)
    Note over SubB,Pre: Independent subagent proceeds unblocked
    SubB->>Pre: read_file(path="src/index.ts")
    Pre->>DB: SELECT status FROM subagent_locks WHERE conv_id=SubB
    DB-->>Pre: status='running'
    Pre-->>SubB: {"decision": "allow"}
    end
```

---

## 2. Subagent HITL State Machine

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> running : Spawn & Initialize
    running --> waiting_hitl : Escalation / ask_question PreToolUse
    waiting_hitl --> hitl_blocked : PostToolUse Skip Detected (TUI Skip)
    waiting_hitl --> resolved : Operator Answer / Approval Received
    hitl_blocked --> resolved : Operator Unblock / --hitl-grant
    hitl_blocked --> aborted : --abort-subagent / --kill-blocked
    resolved --> running : Resume Tool Execution
    running --> completed : Task Finished (LEAF_SCHEMA valid)
    running --> aborted : Breaker Trip / TTL Expiry
    completed --> [*]
    aborted --> [*]
```

---

## 3. SQLite WAL Table Specifications

### 3.1 Table: `hitl_questions`
| Column | Type | Constraints | Description |
| :--- | :--- | :--- | :--- |
| `question_id` | TEXT | PRIMARY KEY | UUID identifier for HITL question (`q-[0-9a-f]{8}`) |
| `session_id` | TEXT | NOT NULL | Root orchestrator session identifier |
| `conversation_id` | TEXT | NOT NULL, FK(`subagent_locks`) | Active conversation initiating question |
| `caller_role` | TEXT | NOT NULL, DEFAULT `'orchestrar'` | Invoking role (strictly L0 owner) |
| `target_subagent_id` | TEXT | FK(`subagent_locks`) | Subagent blocked on human resolution |
| `question_text` | TEXT | NOT NULL | Interactive prompt displayed in user TUI |
| `options_json` | TEXT | NULLABLE | JSON array of options: `["A", "B"]` |
| `status` | TEXT | NOT NULL, DEFAULT `'pending'` | Enum: `'pending'`, `'answered'`, `'skipped'`, `'timeout'`, `'aborted'` |
| `answer_text` | TEXT | NULLABLE | Human answer text; NULL if skipped |
| `skip_reason` | TEXT | NULLABLE | Reason code: `'user_skipped_tui'`, `'empty_response'`, `'operator_abort'` |
| `created_at` | REAL | NOT NULL | Epoch timestamp of PreToolUse emission |
| `resolved_at` | REAL | NULLABLE | Epoch timestamp when answered or skipped |

### 3.2 Table: `subagent_locks` (Updated)
| Column | Type | Constraints | Description |
| :--- | :--- | :--- | :--- |
| `conversation_id` | TEXT | PRIMARY KEY | Unique subagent conversation identifier |
| `role` | TEXT | NOT NULL | Registered role name (`tech-architect`, etc.) |
| `parent_id` | TEXT | NULLABLE | Parent conversation ID |
| `status` | TEXT | NOT NULL, DEFAULT `'pending'` | Enum: `'pending'`, `'running'`, `'waiting_hitl'`, `'hitl_blocked'`, `'resolved'`, `'aborted'`, `'completed'` |
| `timestamp` | REAL | NOT NULL | Last status heartbeat timestamp |
| `expires_at` | REAL | NOT NULL | TTL expiry timestamp (auto-pruned) |
| `metadata_json` | TEXT | NULLABLE | JSON dictionary storing active question UUID, skip reasons, and block telemetry |

### 3.3 Table: `agent_spans`
| Column | Type | Constraints | Description |
| :--- | :--- | :--- | :--- |
| `span_id` | TEXT | PRIMARY KEY | Composite ID: `conv_id:agent_role` |
| `session_id` | TEXT | NULLABLE | Root session / trace identifier |
| `parent_role` | TEXT | NULLABLE | Supervisor role |
| `agent_role` | TEXT | NOT NULL | Target subagent role |
| `status` | TEXT | NOT NULL, DEFAULT `'running'` | Enum: `'running'`, `'waiting_hitl'`, `'hitl_blocked'`, `'resolved'`, `'completed'`, `'failed'`, `'aborted'` |
| `prompt_preview` | TEXT | NULLABLE | Truncated input preview |
| `response_preview` | TEXT | NULLABLE | Truncated output preview |
| `est_tokens` | INTEGER | NOT NULL, DEFAULT 0 | Estimated token consumption |
| `duration_ms` | REAL | NOT NULL, DEFAULT 0.0 | Monotonic execution time in ms |
| `started_at` | REAL | NOT NULL | Span creation timestamp |
| `updated_at` | REAL | NOT NULL | Last status update timestamp |

---

## 4. Hook Contracts (JSON Schemas)

### 4.1 PreToolUse Hook: Blocked Subagent Check (`--pre-tool-check`)
**Input JSON**:
```json
{
  "conversationId": "subagent-conv-101",
  "callerRole": "modular-coder",
  "toolCall": { "name": "run_command", "args": { "CommandLine": "pytest" } },
  "sourceMetadata": { "parentConversationId": "parent-conv-001" }
}
```

**Output JSON (Blocked Case - 0 Tokens, Hermetic Fail)**:
```json
{
  "decision": "deny",
  "reason": "🛡️ HARNESS HITL GATE: Subagent 'subagent-conv-101' is 'hitl_blocked'. Question 'q-8f12a4b1' was skipped by operator.",
  "status": "hitl_blocked",
  "hitl_question_id": "q-8f12a4b1"
}
```

### 4.2 PostToolUse Hook: Telemetry Gate Skip Detection (`--post-tool-telemetry`)
**Input JSON**:
```json
{
  "execution_id": "exec-9921",
  "session_id": "sess-root-001",
  "conversation_id": "root-orchestrar-001",
  "caller_role": "orchestrar",
  "tool_name": "ask_question",
  "args": { "question": "Approve schema migration?", "options": ["yes", "no"] },
  "result": { "status": "skipped", "skipped": true, "answer": null },
  "duration_ms": 1420.5
}
```

**Output JSON**:
```json
{
  "status": "processed",
  "detected_event": "hitl_skipped",
  "question_id": "q-8f12a4b1",
  "blocked_conversations": ["subagent-conv-101"],
  "lock_updates": 1
}
```

---

## 5. Deterministic Abort CLI Contract

Harness operators can deterministically abort blocked subagents via CLI commands in `<10ms`:

| CLI Command | Operation and Transition | JSON Response Contract |
| :--- | :--- | :--- |
| `python3 scripts/harness_state.py --abort-subagent <conv_id>` | Sets `subagent_locks.status = 'aborted'` and `agent_spans.status = 'aborted'`. Prunes open child locks. | `{"status": "aborted", "conversation_id": "<conv_id>", "previous_status": "hitl_blocked", "duration_ms": <dur>}` |
| `python3 scripts/harness_state.py --kill-blocked` | Batch transitions all `hitl_blocked` subagents to `'aborted'`. Flushes orphaned tokens. | `{"status": "killed", "killed_count": <int>, "conversations": ["<id1>", "<id2>"]}` |
