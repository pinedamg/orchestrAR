# Multi-Agent Envelope Protocol & Schema Contracts

Deterministic messaging contract specification governing cross-agent dispatch and completion envelopes within the Antigravity Orchestrator runtime.

```mermaid
sequenceDiagram
    autonumber
    actor User as Human Operator
    participant Sup as Supervisor (orchestrar / code-engineer)
    participant Gate as Lifecycle Gate (Zero-Token OS)
    participant Sub as Worker Subagent (e.g. modular-coder)

    Sup->>Gate: invoke_subagent(OutboundEnvelope)
    Gate->>Gate: Check DAG topology & Circuit Breaker
    Gate->>Sub: Dispatch task context
    alt Standard Completion (Leaf Contract)
        Sub->>Gate: send_message(LeafEnvelope)
        Gate->>Gate: Validate role schema & test evidence
        Gate-->>Sup: Delivery allowed & Lock released
    else Escalation Required (HITL)
        Sub->>Gate: send_message(EscalationEnvelope)
        Gate->>Gate: Transition lock to 'waiting_hitl'
        Gate-->>Sup: Forward escalation question
        Sup->>User: Prompt operator for decision
    else Worker Failure (Error Contract)
        Sub->>Gate: send_message(ErrorEnvelope)
        Gate->>Gate: Log failure span & release lock
        Gate-->>Sup: Deliver structured failure reason
    end
```

---

## 1. Outbound Envelope (Supervisor -> Worker)

Dispatched via `invoke_subagent` or downstream delegator.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "OutboundSubagentEnvelope",
  "type": "object",
  "required": ["TypeName", "Prompt"],
  "properties": {
    "TypeName": {
      "type": "string",
      "enum": [
        "product-lead", "tech-architect", "code-engineer", "qa-auditor",
        "sre-operator", "requirements-analyst", "risk-evaluator",
        "schema-designer", "tech-researcher", "test-builder",
        "modular-coder", "dynamic-tester", "health-auditor"
      ]
    },
    "Prompt": {
      "type": "string",
      "minLength": 30,
      "description": "Exhaustive task specification, acceptance criteria, and parent conversation ID"
    },
    "SessionId": {
      "type": "string",
      "description": "Optional parent session or trace identifier"
    }
  },
  "additionalProperties": false
}
```

---

## 2. Inbound Envelope: Leaf Completion Contract (Worker -> Supervisor)

Sent via `send_message` with `Recipient: <caller_id>`. Must strictly adhere to the role's contract keys.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "InboundLeafEnvelope",
  "type": "object",
  "required": ["role", "data"],
  "properties": {
    "role": {
      "type": "string",
      "enum": [
        "modular-coder", "test-builder", "health-auditor", "dynamic-tester",
        "requirements-analyst", "risk-evaluator", "schema-designer", "tech-researcher"
      ]
    },
    "data": {
      "type": "object",
      "description": "Payload matching the leaf schema contract defined for the specific role."
    }
  },
  "additionalProperties": false
}
```

### Role-Specific Leaf Data Contracts

| Role | Required Contract Keys | Type Checking Constraints |
|---|---|---|
| `modular-coder` | `test_status`, `files_modified`, `files_created`, `line_counts` | `test_status`: string; files: string[]; lines: integer |
| `test-builder` | `test_file`, `test_status`, `expected_failure_reason` | `test_file`: string; `test_status`: string |
| `health-auditor` | `verdict`, `automated_audit_status`, `violations`, `refactoring_required` | `verdict`: "PASS"\|"FAIL"; `violations`: string[] |
| `dynamic-tester` | `status`, `tested_endpoints`, `diagnosis` | `status`: string; `tested_endpoints`: string[] |
| `requirements-analyst` | `feature_name`, `business_goal`, `acceptance_criteria`, `non_goals` | `feature_name`: string; `acceptance_criteria`: string[] |
| `risk-evaluator` | `verdict`, `roi_score`, `ux_score`, `scalability_score`, `mandatory_conditions` | scores: number (0-10); `verdict`: "GO"\|"NO-GO" |
| `schema-designer` | `contract_files`, `data_models`, `dbml_files`, `mermaid_diagram_paths` | arrays of strings |
| `tech-researcher` | `topic`, `target_version`, `canonical_signatures`, `supported_patterns`, `deprecated_patterns` | arrays and strings |

---

## 3. Inbound Envelope: Escalation Contract (Worker -> Supervisor)

Dispatched when a background worker needs operator input (e.g., choice between breaking alternatives). Bypasses leaf role validation and transitions lock to `waiting_hitl`.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "InboundEscalationEnvelope",
  "type": "object",
  "required": ["status", "question", "options"],
  "properties": {
    "status": {
      "type": "string",
      "enum": ["escalation_required", "waiting_hitl", "clarification_needed"]
    },
    "question": {
      "type": "string",
      "minLength": 10,
      "description": "Clear human-readable question explaining the trade-off"
    },
    "options": {
      "type": "array",
      "items": { "type": "string" },
      "minItems": 2,
      "description": "List of explicit options presented to the operator"
    },
    "context": {
      "type": "string",
      "description": "Optional background detailing why autonomous execution stopped"
    },
    "suggested_default": {
      "type": "string",
      "description": "Recommended option if operator provides empty input"
    }
  },
  "additionalProperties": false
}
```

---

## 4. Inbound Envelope: Error Contract (Worker -> Supervisor)

Dispatched when a worker encounters unrecoverable failure or blocked state. Bypasses normal leaf schema rejection while ensuring structured triage.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "InboundErrorEnvelope",
  "type": "object",
  "required": ["status", "error"],
  "properties": {
    "status": {
      "type": "string",
      "enum": ["error", "failed"]
    },
    "error": {
      "type": "string",
      "minLength": 5,
      "description": "High-level summary of failure reason"
    },
    "reason": {
      "type": "string",
      "description": "Detailed explanation or underlying root cause"
    },
    "code": {
      "type": "string",
      "description": "Machine-readable error classification code (e.g. ERR_MISSING_DEPENDENCY)"
    },
    "stack_or_details": {
      "type": "string",
      "description": "Raw traceback or tool output excerpt"
    }
  },
  "additionalProperties": false
}
```
