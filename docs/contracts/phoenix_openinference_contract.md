# Semantic Mapping Contract: OpenInference and OpenTelemetry for Phoenix

Formal specification of the mapping between the orchestrAR telemetry bus and the **OpenInference** and **OpenTelemetry** semantic standards for Arize Phoenix.

```mermaid
flowchart TD
    subgraph Trace ["OTel Trace: 32-hex derived from session_id"]
        AgentSpan["AGENT Span (Root)<br/>openinference.span.kind = AGENT<br/>subagent.role, session.id"]
        
        ToolSpan["TOOL Span (Child of AGENT)<br/>openinference.span.kind = TOOL<br/>tool.name, tool.parameters, status"]
        
        HealSpan["CHAIN Span: Auto-Healing (Child of TOOL)<br/>openinference.span.kind = CHAIN<br/>healing.tier, healing.status, error.type"]
        
        AgentSpan --> ToolSpan
        ToolSpan --> HealSpan
    end
```

---

## 1. Hierarchy Mapping and ID Derivation

To guarantee idempotency and consistency across reloads or re-exports, OTel identifiers are generated deterministically from SQLite primary keys:

| OTel Parameter | Required Length | Derivation Formula |
| :--- | :--- | :--- |
| **Trace ID** | 128 bits (32 hex characters) | `md5(session_id).hexdigest()` (or `uuid5(NAMESPACE_URL, session_id).hex`) |
| **Agent Root Span ID** | 64 bits (16 hex characters) | `md5(session_id + ":agent_root")[:16]` |
| **Tool Execution Span ID** | 64 bits (16 hex characters) | `md5("tool:" + execution_id)[:16]` |
| **Auto-Heal Span ID** | 64 bits (16 hex characters) | `md5("heal:" + event_id)[:16]` |
| **Circuit Breaker Span ID** | 64 bits (16 hex characters) | `md5("breaker:" + event_id)[:16]` |

---

## 2. Attribute Contracts by Span Type

### A. Subagent Lifecycle Span (`openinference.span.kind = "AGENT"`)
Represents the full turn or invocation of the subagent.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "AgentSpanAttributes",
  "type": "object",
  "required": [
    "openinference.span.kind",
    "session.id",
    "agent.role"
  ],
  "properties": {
    "openinference.span.kind": { "type": "string", "const": "AGENT" },
    "session.id": { "type": "string" },
    "agent.role": { "type": "string" },
    "input.value": { "type": "string", "description": "Prompt or input message received" },
    "output.value": { "type": "string", "description": "Completion message delivered via send_message" },
    "agent.sanitized_bytes": { "type": "integer" },
    "agent.validation_status": { "type": "string", "enum": ["valid", "sanitized", "rejected", "leaked"] }
  }
}
```

### B. Tool Execution Span (`openinference.span.kind = "TOOL"`)
Represents the subagent's invocation of system or MCP tools.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "ToolSpanAttributes",
  "type": "object",
  "required": [
    "openinference.span.kind",
    "tool.name",
    "tool.execution_id",
    "tool.status"
  ],
  "properties": {
    "openinference.span.kind": { "type": "string", "const": "TOOL" },
    "tool.execution_id": { "type": "string", "format": "uuid" },
    "tool.name": { "type": "string" },
    "tool.parameters": { "type": "string", "description": "Serialized JSON or preview of arguments" },
    "tool.status": { "type": "string", "enum": ["success", "failed", "timeout", "blocked"] },
    "tool.exit_code": { "type": ["integer", "null"] },
    "duration_ms": { "type": "number" },
    "error.type": { "type": ["string", "null"] },
    "error.message": { "type": ["string", "null"] }
  }
}
```

### C. Auto-Healing & Circuit Breaker Span (`openinference.span.kind = "CHAIN"`)
Represents a diagnostic self-correction intervention or a circuit breaker trip.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "AutoHealSpanAttributes",
  "type": "object",
  "required": [
    "openinference.span.kind",
    "healing.tier",
    "healing.status",
    "healing.tool_name",
    "healing.error_signature"
  ],
  "properties": {
    "openinference.span.kind": { "type": "string", "const": "CHAIN" },
    "healing.tier": {
      "type": "string",
      "enum": ["L1_TRANSPARENT", "L2_DIAGNOSTIC", "BREAKER_TRIPPED"]
    },
    "healing.status": {
      "type": "string",
      "enum": ["attempted", "healed", "failed", "escalated"]
    },
    "healing.tool_name": { "type": "string" },
    "healing.error_type": { "type": "string" },
    "healing.error_signature": { "type": "string" },
    "healing.pattern_id": { "type": ["string", "null"] },
    "healing.hypothesis": { "type": ["string", "null"] },
    "healing.action_applied": { "type": "string" },
    "healing.retry_count": { "type": "integer", "minimum": 1 },
    "healing.duration_ms": { "type": "number", "minimum": 0.0 }
  }
}
```

---

## 3. OTel Status Mapping (StatusCode)

The syncer maps the result to the standard OTel convention:
- **`StatusCode.OK`**:
  - `tool.status == 'success'`
  - `healing.status == 'healed'`
- **`StatusCode.ERROR`**:
  - `tool.status in ('failed', 'timeout', 'blocked')` (if not auto-healed at L1)
  - `healing.status in ('failed', 'escalated')`
  - `healing.tier == 'BREAKER_TRIPPED'`

---

## 4. OTLP HTTP Export Structure

The payload dispatched to `http://localhost:6006/v1/traces` conforms to the standard OTLP v1 protocol:
```json
{
  "resourceSpans": [
    {
      "resource": {
        "attributes": [
          { "key": "service.name", "value": { "stringValue": "orchestrar" } },
          { "key": "service.version", "value": { "stringValue": "2026.1" } },
          { "key": "telemetry.sdk.language", "value": { "stringValue": "python" } }
        ]
      },
      "scopeSpans": [
        {
          "scope": { "name": "antigravity.phoenix_exporter", "version": "1.0.0" },
          "spans": [
            {
              "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
              "spanId": "00f067aa0ba902b7",
              "parentSpanId": "5fb397be34d23b0f",
              "name": "auto_heal::L1_TRANSPARENT",
              "kind": 1,
              "startTimeUnixNano": 1793400000000000000,
              "endTimeUnixNano": 1793400000015000000,
              "attributes": [
                { "key": "openinference.span.kind", "value": { "stringValue": "CHAIN" } },
                { "key": "healing.tier", "value": { "stringValue": "L1_TRANSPARENT" } },
                { "key": "healing.status", "value": { "stringValue": "healed" } },
                { "key": "healing.action_applied", "value": { "stringValue": "regex_strip_noise" } }
              ],
              "status": { "code": 1 }
            }
          ]
        }
      ]
    }
  ]
}
```
