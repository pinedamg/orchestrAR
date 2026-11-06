# Telemetry Contract: Auto-Healing Taxonomy and Phoenix Filters

Detailed specification of the auto-healing tier classification and the filtering protocol in the Arize Phoenix UI for orchestrAR subagents.

```mermaid
sequenceDiagram
    autonumber
    participant Sub as Subagent
    participant Engine as Auto-Heal Engine (auto_heal.py)
    participant Mem as Memory (error_patterns.json)
    participant CB as Semantic Circuit Breaker
    participant DB as SQLite (harness_telemetry.db)
    participant Phoenix as Arize Phoenix (UI)

    Sub->>Engine: Execution error detected
    alt Tier L1: Deterministic Autofix / Syntax
        Engine->>Engine: Aplicar L1 (Regex / AST / PATH fix)
        Engine->>DB: INSERT auto_heal_events (tier='L1_TRANSPARENT', status='healed')
        Engine-->>Sub: Retry tool with transparent success
    else Tier L2: Memory or ModernBERT Diagnosis
        Engine->>Mem: Look up error signature (exact or ModernBERT cosine >= 0.58)
        alt Pattern Found & Verified
            Engine->>DB: INSERT auto_heal_events (tier='L2_DIAGNOSTIC', pattern_id='ERR-003', status='healed')
            Engine-->>Sub: Apply learned resolution
        else No Match / Consecutive Failure >= 3
            Engine->>CB: Evaluate repetition within time window
            CB->>DB: INSERT circuit_breaker_events & auto_heal_events (tier='BREAKER_TRIPPED')
            CB-->>Sub: Breaker Tripped -> Pause and escalate to HITL
        end
    end
    Note over DB,Phoenix: OTLP syncer forwards events to Phoenix UI
```

---

## 1. Auto-Healing Intervention Taxonomy

Each auto-healing intervention must be classified unambiguously into one of three tiers:

| Tier | Nature and Mechanism | Latency | Token Cost | Success Criterion |
| :--- | :--- | :--- | :--- | :--- |
| **`L1_TRANSPARENT`** | Lexical correction, regex sanitization, creation of missing directories, SQLite lock retries. | `< 15ms` | `$0` | The retried tool returns `status='success'`. |
| **`L2_DIAGNOSTIC`** | Lookup in `.agents/memory/error_patterns.json`, semantic search with ModernBERT (`score >= 0.58`), guided hypothesis application. | `50 - 400ms` | `$0` (local) | A verification test runs and passes (`GREEN`). |
| **`BREAKER_TRIPPED`** | Infinite-loop detection (>= 2 or 3 consecutive identical failures) or turn budget exhaustion. | `< 5ms` | `$0` | The subagent is aborted and the event is sent to quarantine (`dead_letter_spans`) and HITL. |

---

## 2. Data Contract: Auto-Healing Event (`auto_heal_events`)

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "AutoHealEventPayload",
  "type": "object",
  "required": [
    "event_id", "session_id", "tier", "tool_name",
    "error_type", "error_signature", "action_applied", "status", "created_at"
  ],
  "properties": {
    "event_id": { "type": "string", "format": "uuid" },
    "session_id": { "type": "string" },
    "tool_execution_id": { "type": ["string", "null"] },
    "tier": {
      "type": "string",
      "enum": ["L1_TRANSPARENT", "L2_DIAGNOSTIC", "BREAKER_TRIPPED"]
    },
    "tool_name": { "type": "string" },
    "error_type": { "type": "string" },
    "error_signature": { "type": "string" },
    "pattern_id": { "type": ["string", "null"] },
    "hypothesis_text": { "type": ["string", "null"] },
    "action_applied": { "type": "string" },
    "status": {
      "type": "string",
      "enum": ["attempted", "healed", "failed", "escalated"]
    },
    "retry_count": { "type": "integer", "minimum": 1, "default": 1 },
    "duration_ms": { "type": "number", "minimum": 0.0 },
    "created_at": { "type": "number" }
  },
  "additionalProperties": false
}
```

---

## 3. Visualization and Filter Protocol in Phoenix UI

Arize Phoenix exposes powerful selectors over indexed span attributes in its UI (`http://localhost:6006`).

### Key Selectors and Filters

| Diagnostic Goal | Filter Expression in the Phoenix Search Bar |
| :--- | :--- |
| **View all Transparent L1 Auto-Heals** | `attributes.healing.tier = "L1_TRANSPARENT"` |
| **View L2 Auto-Heals Resolved from Memory** | `attributes.healing.tier = "L2_DIAGNOSTIC" AND attributes.healing.status = "healed"` |
| **Detect Tripped Circuit Breakers** | `attributes.healing.tier = "BREAKER_TRIPPED"` |
| **Filter by Specific Error Pattern** | `attributes.healing.pattern_id = "ERR-003"` |
| **View Unrecoverable Errors Escalated to HITL** | `attributes.healing.status = "escalated" OR status_code = "ERROR"` |
| **Trace Failed Tool Spans** | `openinference.span.kind = "TOOL" AND attributes.tool.status = "failed"` |

### Visual Labels (Span Tags) in the UI
The exporter attaches native visual labels in Phoenix:
1. `tag:auto_healed`: Set to `true` to highlight automatically recovered traces in green.
2. `tag:loop_detected`: Set to `true` when the Circuit Breaker trips.
3. `tag:hitl_escalated`: Set to `true` on traces that required operator intervention.
