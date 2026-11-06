# Interface Contract: Multi-Agent Observability and Telemetry Hooks

Formal contract specification between lifecycle hooks (`subagent_lifecycle_gate.py`, pre/post tool hooks) and the persistent telemetry bus (`harness_telemetry.db`).

```mermaid
sequenceDiagram
    autonumber
    participant Sub as Subagent / Worker
    participant Hook as Lifecycle Hooks
    participant Linter as Linter L1/L2
    participant CB as Semantic Circuit Breaker
    participant TelDB as harness_telemetry.db

    Sub->>Hook: Tool invocation (--pre-tool-check)
    Hook->>CB: Evaluate semantic repetition (args_hash)
    alt Breaker Tripped (>= 3 identical failures)
        CB->>TelDB: Insertar circuit_breaker_events
        CB-->>Sub: Error 429: Loop detected -> Force Remediation/HITL
    else Breaker Closed
        Hook->>TelDB: Insertar tool_executions (status='running')
        Hook-->>Sub: Authorize execution
    end

    Sub->>Hook: Tool end (--post-tool-check)
    Hook->>TelDB: Update tool_executions (status, duration_ms, error)

    Sub->>Hook: send_message(payload)
    Hook->>Linter: Validate payload
    Linter->>Linter: L1: Detect leaks (<SYSTEM_MESSAGE>, emojis)
    Linter->>Linter: L2: Validate against LEAF_SCHEMAS[role]
    Linter->>TelDB: Insertar agent_messages (raw, sanitized, validation_status)
    alt Invalid Payload or Critical Leak
        Hook->>TelDB: Insertar dead_letter_spans (if unrecoverable)
        Hook-->>Sub: Error 400: ERR_PROTOCOL_VIOLATION
    else Valid Payload
        Hook-->>Sub: Accept message delivery
    end
```

---

## 1. Contract: Pre-Tool Execution (`on_pre_tool_call`)

Invoked before dispatching any tool. Records the start and evaluates the circuit breaker.

### JSON Payload Contract
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "PreToolExecutionPayload",
  "type": "object",
  "required": ["execution_id", "session_id", "tool_name", "args_hash", "created_at"],
  "properties": {
    "execution_id": { "type": "string", "format": "uuid" },
    "session_id": { "type": "string" },
    "tool_name": { "type": "string" },
    "args_hash": { "type": "string", "minLength": 8, "maxLength": 64 },
    "args_preview": { "type": "string", "maxLength": 500 },
    "created_at": { "type": "number", "description": "Epoch timestamp in seconds" }
  },
  "additionalProperties": false
}
```

---

## 2. Contract: Post-Tool Execution (`on_post_tool_call`)

Invoked immediately after a tool finishes executing. Updates duration and failure metrics.

### JSON Payload Contract
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "PostToolExecutionPayload",
  "type": "object",
  "required": ["execution_id", "status", "duration_ms"],
  "properties": {
    "execution_id": { "type": "string", "format": "uuid" },
    "status": { "type": "string", "enum": ["success", "failed", "timeout", "blocked"] },
    "exit_code": { "type": ["integer", "null"] },
    "duration_ms": { "type": "number", "minimum": 0.0 },
    "error_type": { "type": ["string", "null"] },
    "error_message": { "type": ["string", "null"], "maxLength": 1000 }
  },
  "additionalProperties": false
}
```

---

## 3. Contract: Message Audit and Linter (`on_agent_message`)

Invoked when `send_message` is intercepted. Runs L1 lexical filtering and L2 per-role contract validation.

### JSON Payload Contract
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "AgentMessageAuditPayload",
  "type": "object",
  "required": [
    "message_id", "session_id", "sender_role", "recipient_id",
    "raw_size_bytes", "sanitized_size_bytes", "emoji_count",
    "validation_status", "created_at"
  ],
  "properties": {
    "message_id": { "type": "string", "format": "uuid" },
    "session_id": { "type": "string" },
    "sender_role": { "type": "string" },
    "recipient_id": { "type": "string" },
    "raw_size_bytes": { "type": "integer", "minimum": 0 },
    "sanitized_size_bytes": { "type": "integer", "minimum": 0 },
    "emoji_count": { "type": "integer", "minimum": 0 },
    "validation_status": {
      "type": "string",
      "enum": ["valid", "sanitized", "rejected", "leaked"]
    },
    "error_details": { "type": ["string", "null"] },
    "created_at": { "type": "number" }
  },
  "additionalProperties": false
}
```

---

## 4. Contract: HITL Escalation Audit (`on_hitl_escalation`)

Records the start, resolution, and latency metrics of requests to human operators.

### JSON Payload Contract
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "HitlEscalationPayload",
  "type": "object",
  "required": ["escalation_id", "session_id", "subagent_role", "question", "options", "status", "created_at"],
  "properties": {
    "escalation_id": { "type": "string", "format": "uuid" },
    "session_id": { "type": "string" },
    "subagent_role": { "type": "string" },
    "question": { "type": "string", "minLength": 10 },
    "options": { "type": "array", "items": { "type": "string" }, "minItems": 2 },
    "target_command_hash": { "type": ["string", "null"] },
    "status": { "type": "string", "enum": ["pending", "approved", "rejected", "timeout", "aborted"] },
    "created_at": { "type": "number" },
    "resolved_at": { "type": ["number", "null"] },
    "latency_seconds": { "type": ["number", "null"] }
  },
  "additionalProperties": false
}
```

---

## 5. Contract: Circuit Breaker and Dead-Letter Events

```mermaid
flowchart LR
    Breaker[Circuit Breaker Monitor] -->|Breach Window| CBEvent[circuit_breaker_events]
    CBEvent --> Action{Action Taken}
    Action -->|remediate| AutoHeal[Bounded Auto-Healing Cycle]
    Action -->|dead_letter| Quarantine[dead_letter_spans]
    Quarantine --> HITL[Mandatory Manual Escalation]
```

### Circuit Breaker Event Payload
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "CircuitBreakerEventPayload",
  "type": "object",
  "required": ["event_id", "session_id", "breaker_type", "signature", "trigger_count", "window_seconds", "action_taken", "created_at"],
  "properties": {
    "event_id": { "type": "string", "format": "uuid" },
    "session_id": { "type": "string" },
    "breaker_type": { "type": "string", "enum": ["repetitive_tool", "identical_error", "turn_budget"] },
    "signature": { "type": "string" },
    "trigger_count": { "type": "integer", "minimum": 1 },
    "window_seconds": { "type": "number", "minimum": 1.0 },
    "action_taken": { "type": "string", "enum": ["tripped", "throttled", "escalated", "auto_heal"] },
    "created_at": { "type": "number" }
  },
  "additionalProperties": false
}
```

### Dead-Letter Span Payload
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "DeadLetterSpanPayload",
  "type": "object",
  "required": ["span_id", "session_id", "failure_code", "details", "created_at"],
  "properties": {
    "span_id": { "type": "string" },
    "session_id": { "type": "string" },
    "failure_code": { "type": "string", "enum": ["ERR_CIRCUIT_TRIPPED", "ERR_PROTOCOL_VIOLATION", "ERR_BUDGET_EXCEEDED"] },
    "details": { "type": "object" },
    "created_at": { "type": "number" }
  },
  "additionalProperties": false
}
```
