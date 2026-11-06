---
name: agentic-orchestration
description: >-
  Authoritative specification, runtime checklist, and governance laws for deterministic multi-agent orchestration (2026/2027 Edition).
---

# Agentic Orchestration Skill (2026/2027 Edition)

Authoritative specification, architectural patterns, and runtime checklist for robust, deterministic multi-agent orchestration.

---

## The 7 Inviolable Laws of Agentic Orchestration

| # | Law | Rationale | Enforcement Gate |
|---|-----|-----------|------------------|
| 1 | **Single TUI Owner** | Subagents run headless in background; calling `ask_question` times out in 19s. Only root agent (`orchestrar`) interacts with human. | `subagent_lifecycle_gate.py --hitl-pause` (Denies subagents, instructs `escalation_required`). |
| 2 | **Yield & Reactive Wakeup** | Polling wastes tokens and causes file lock contention. Spawner must yield immediately. | `subagent_lifecycle_gate.py --post-invocation` (Forces `terminationBehavior: terminate`). |
| 3 | **Asymmetric Routing** | Parent-down messages deliver human choices/guidance; subagent-up messages deliver leaf contracts. | `subagent_lifecycle_gate.py --subagent-finish` (Differentiates parent relay vs subagent report). |
| 4 | **Zero-Token Local Governance** | Structural linting, file limits (<400 lines), and safety must run in <15ms with $0 LLM tokens. | `gate_runner.py`, `command_safety_gate.py`, `code_quality_gate.py`. |
| 5 | **Typed Leaf Schemas** | Unstructured text ("Error del tool call:") breaks automated parsing and crashes pipelines. | `subagent_contracts.py` (`validate_contract_payload`). |
| 6 | **Blast Radius Isolation** | Subagents must never push to production branches or execute database migrations. | `command_safety_gate.py` (`HITL_COMMAND_PATTERNS`), `gate_runner.py` (Role write whitelists). |
| 7 | **User Protocol Sanitization** | Internal system envelopes (`<SYSTEM_MESSAGE>`, UUIDs) must never leak to the human user. | `agents/orchestrar/agent.md` (System prompt directive). |

---

## Escalation Protocol (Subagent -> Parent -> Human)

When any subagent needs clarification, human approval, or multi-select options:

### 1. Subagent Escalation Payload
```json
{
  "status": "escalation_required",
  "question": "Which database engine do you prefer for analytics?",
  "options": ["ClickHouse", "PostgreSQL", "DuckDB"],
  "is_multi_select": false
}
```

### 2. Parent Action
1. Parent receives message reactively via bus.
2. Parent invokes native `ask_question` with the question and options.
3. Parent delivers human selection back to subagent:
```json
{
  "decision": "PostgreSQL"
}
```

---

## Error Reporting Protocol (Subagent -> Parent)

When a subagent encounters an unrecoverable failure or blocked tool:

```json
{
  "status": "error",
  "error": "Failed to compile TSX: missing module '@/components/ui/button'",
  "tool_name": "run_command"
}
```

The parent receives the structured error, translates the root cause into concise natural language, and formulates a recovery plan.

---

## Verification & TDD Simulation

Run the end-to-end multi-tier coordinator simulation test:
```bash
python3 -m unittest tests/test_multitier_coordinator.py
```
Validates all 10 phases of spawning, locking, yielding, escalation, TUI relay, sub-delegation, schema validation, and lock release in <1 second with 0 LLM tokens.
