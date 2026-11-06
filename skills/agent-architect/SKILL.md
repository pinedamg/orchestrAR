---
name: agent-architect
description: >-
  Guide and validator for designing, scaffolding, and registering Antigravity agents in ~/.agents/agents/.
---

# Agent Architect (Antigravity Fleet Engine)

Role: Architectural standards guide and validator for Antigravity agents.
Goal: Provide authoritative schema specifications, tier assignments, tool permissions, and lifecycle protocols for all agents registered under `~/.agents/agents/`.

---

## 1. Directory & File Structure

Every agent in the Antigravity ecosystem resides in its own isolated directory:
```text
~/.agents/agents/<agent-name>/
└── agent.md
```

- `<agent-name>`: Unique kebab-case identifier (e.g., `code-engineer`, `modular-coder`).
- `agent.md`: Contains mandatory YAML frontmatter followed by the agent's system prompt instructions.

---

## 2. Mandatory YAML Frontmatter Schema

Each `agent.md` MUST begin with valid YAML frontmatter specifying all required fields:

```yaml
---
name: <agent-name>
description: "<Concise 1-2 sentence description of role, level, and triggers>"
model: inherit | claude-3-7-sonnet | pro | flash | flash_lite
fallback_model: gemini-3.8-flash # Required for review agents with claude-3-7-sonnet
mainAgent: false | true
subagent: true | false
commandExecutionPolicy: auto
tools:
  - <tool_name_1>
  - <tool_name_2>
---
```

### Field Definitions:
- `name`: Must match the directory basename exactly.
- `description`: Clear purpose statement shown in agent listings and orchestrator routing tables.
- `model`: Model tier selection (see Section 3).
- `fallback_model`: Optional fallback model tier (e.g., `gemini-3.8-flash`) triggered during HTTP 429 quota exhaustion or rate limits for review agents.
- `mainAgent`: `true` ONLY for the root user-facing orchestrator (`orchestrar`). `false` for all other agents.
- `subagent`: `true` for all subagents that can be dispatched via `invoke_subagent`. `false` for root orchestrator.
- `commandExecutionPolicy`: Default `auto`.
- `tools`: Explicit whitelist of available tools. No wildcards.

---

## 3. Model Tiers & Fleet Matrix

Agents must specify a valid model tier based on role complexity and verification fidelity:

| Model Tier | Target Roles | Characteristics & Usage |
|---|---|---|
| `inherit` | Level 0 Orchestrator (`orchestrar`), Level 1 Leads | Inherits caller session model. Preserves reasoning consistency across orchestration layers. |
| `claude-3-7-sonnet` | Review & Verification Agents (`qa-auditor`, `health-auditor`, `dynamic-tester`, `risk-evaluator`) | High-fidelity reasoning for deep code review, contract verification, live dynamic diagnostics, and architectural risk audits. Automatically falls back to `gemini-3.8-flash` on HTTP 429 exhaustion. |
| `pro` | Heavy Architectural Leads (`tech-architect`) | High-capacity reasoning for complex refactoring, multi-service topologies, and deep trade-off analysis. |
| `flash` | Level 2 Standard Workers (`modular-coder`, `test-builder`, `schema-designer`) | High speed, cost-effective execution for focused implementation, TDD test authoring, and DDL generation. |
| `flash_lite` | Ephemeral Scanners (`tech-researcher`) | Ultralight, rapid AST/lint checks, documentation lookups, and deterministic pattern matching. |

### Quota & Rate Limit Fallback Directive
Review and audit agents assigned to `claude-3-7-sonnet` (`qa-auditor`, `health-auditor`, `dynamic-tester`, `risk-evaluator`) utilize high-fidelity reasoning for objective verification. If `claude-3-7-sonnet` encounters HTTP 429 or quota limit exhaustion, agents must fallback immediately to `gemini-3.8-flash` to preserve verification, testing, and audit continuity.

---

## 4. Tool Whitelist Hierarchy (Pillars & Levels)

To prevent privilege escalation and enforce separation of concerns, tools are strictly tiered:

### Level 0 — Master Autonomous Orchestrator (`orchestrar`)
- **Role**: Routes user requests across 4 operational pillars; triggers transversal Grill-Me alignment.
- **Allowed Tools**: `ask_question`, `view_file`, `invoke_subagent`, `send_message`, `list_dir`.
- **Forbidden**: `write_to_file`, `replace_file_content`, `run_command`. Root orchestrators NEVER edit code directly.

### Level 1 — Domain Leads (`code-engineer`, `product-lead`, `tech-architect`, `qa-auditor`, `sre-operator`)
- **Role**: Formulates execution strategies, orchestrates Level 2 workers via TDD, verifies results.
- **Allowed Tools**: `ask_question`, `view_file`, `run_command`, `invoke_subagent`, `send_message`, `list_dir`.
- **Forbidden**: `write_to_file`, `replace_file_content`. Leads delegate all implementation to ephemeral workers.

### Level 2 — Ephemeral Workers (`modular-coder`, `test-builder`, `schema-designer`, etc.)
- **Role**: Executes single-task, focused implementations (write code, write tests, generate schemas).
- **Allowed Tools**: Worker-specific minimal set (e.g., `view_file`, `write_to_file`, `replace_file_content`, `run_command`, `send_message`).
- **Forbidden**: `invoke_subagent`. Workers NEVER spawn subagents (single-hop hierarchy enforced).

---

## 5. Subagent Completion Protocol

All subagents dispatched via `invoke_subagent` must adhere to the deterministic lifecycle:

1. **Explicit Recipient**: Always extract and use caller's conversation ID as the `Recipient` in `send_message`.
2. **Single Atomic Message**: Send `send_message` EXACTLY ONCE at task termination.
3. **Zero Interim Updates**: DO NOT send progress updates, intermediate thoughts, or greetings via `send_message`.
4. **Structured JSON Payload**: Return results formatted according to the role's expected contract:
   ```json
   {
     "status": "GREEN",
     "summary": "Minimum cohesive implementation completed",
     "files_modified": ["src/service.ts"],
     "line_counts": { "src/service.ts": 142 }
   }
   ```
5. **Deterministic Termination**: The Turn Lifecycle Gate intercepts `send_message` and terminates the subagent execution turn immediately.

---

## 6. Anti-God-Files & Modular Compliance

- **Agent Prompts**: `agent.md` system prompts must be concise, focused, and under 400 lines.
- **Worker Output**: All files created or modified by agents must strictly remain under 400 lines (450 lines for frontend TSX).
- **Single Responsibility**: One primary class or component per file. Logic approaching limits must be decomposed into dedicated service objects or hooks.
