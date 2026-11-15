# AGENTS.md — Constitution and Hierarchy of orchestrAR

This document serves as the inviolable constitution and runtime governance contract for all agents operating within `orchestrAR`.

---

## 1. The 8 Inviolable Laws of Agentic Orchestration

Every action, tool execution, and state transition within `orchestrAR` is bounded by 8 deterministic laws enforced at `PreToolUse` and `PostToolUse` lifecycle boundaries:

| Law | Title | Invariant & Enforcement | Kernel Module |
| :--- | :--- | :--- | :--- |
| **Law 1** | **Single TUI Owner** | Only root `orchestrar` (L0) interacts with user UI/CLI. L1/L2 workers must strictly communicate upwards via typed JSON payloads through `send_message`. | `scripts/subagent_lifecycle_gate.py` |
| **Law 2** | **Anti-God-Files (<400L)** | No code file may exceed 400 lines (450 for TSX; soft limit 250 lines). Legacy file delta is capped at +30 lines. Specs and docs strictly <250 lines. | `scripts/check_god_files.py` / `scripts/gate_runner.py` |
| **Law 3** | **Command Safety & HITL Grants** | Destructive shell commands (`rm -rf`, `mkfs`, raw `dd`, unprompted `sudo` without `-A`) are hard-blocked unless authorized by an unexpired single-use HITL token. | `scripts/command_safety_gate.py` / `scripts/hitl_approval_manager.py` |
| **Law 4** | **Hierarchy & Concurrency Locks** | Strict 3-tier DAG: L0 Root -> L1 Domain Leads -> L2 Ephemeral Leaves. L2 leaf subagents are strictly forbidden from spawning subagents. Locks persisted in SQLite WAL. | `scripts/subagent_contracts.py` / `scripts/harness_state.py` |
| **Law 5** | **Semantic Loop Circuit Breaker** | Three consecutive identical tool errors or syntax failures trip the breaker, halting execution and triggering deterministic auto-heal or structured supervisor escalation. | `scripts/telemetry_manager.py` / `scripts/auto_heal.py` |
| **Law 6** | **Exception & Protocol Sanitization** | Raw stack traces, environment variables, internal paths, and simulated protocol tokens (`<SYSTEM_MESSAGE>`) are blocked and stripped before propagating upstream. | `scripts/subagent_lifecycle_helpers.py` / `scripts/validate_syntax.py` |
| **Law 7** | **Zero-Network Hermetic Verification** | All safety gates, hierarchy contracts, and state transitions execute hermetically offline with zero LLM token consumption in `<1s` via automated test suites. | `tests/` (`unittest` suite) |
| **Law 8** | **Authoritative Docs Preflight** | When tasked with fixing a bug or adding a feature, agents MUST review official Antigravity docs (`https://antigravity.google/docs/subagents.md`, `/hooks.md`, `/sidecars.md`, `/skills.md`, etc.) before design or coding. | `scripts/gate_runner.py` / `rules/` |

---

## 2. Multi-Tier Agent Role Matrix (L0 – L2)

```mermaid
flowchart TD
    subgraph L0_Tier ["Level 0: Root Orchestrator"]
        L0["orchestrar\n(mainAgent: true, TUI Owner)"]
    end

    subgraph L1_Tier ["Level 1: Domain Leads (Supervisores)"]
        TA["tech-architect\n(System Design & Contracts)"]
        CE["code-engineer\n(TDD Red/Green Execution)"]
        QA["qa-auditor\n(Static & Dynamic Verification)"]
        PL["product-lead\n(Requirements & PRDs)"]
        SO["sre-operator\n(Cloud, Coolify & Infra)"]
    end

    subgraph L2_Tier ["Level 2: Ephemeral Leaves (Workers — invoke_subagent FORBIDDEN)"]
        SD["schema-designer"]
        RE["requirements-analyst"]
        TR["tech-researcher"]
        MC["modular-coder"]
        TB["test-builder"]
        DT["dynamic-tester"]
        HA["health-auditor"]
        RK["risk-evaluator"]
    end

    L0 --> TA & CE & QA & PL & SO
    TA --> SD & RK & TR
    CE --> TB & MC & TR & HA
    QA --> DT & HA
    PL --> RE & TR
    SO --> RK
```

### Role Specifications

| Tier | Role Name | Allowed Spawns | Output Schema Contract | Allowed Write Boundaries |
| :--- | :--- | :--- | :--- | :--- |
| **L0** | `orchestrar` | `tech-architect`, `code-engineer`, `qa-auditor`, `product-lead`, `sre-operator` | Direct User Response | Unrestricted repo scope |
| **L1** | `tech-architect` | `schema-designer`, `risk-evaluator`, `tech-researcher` | `L1_SCHEMAS["tech-architect"]` | Strictly contracts & design |
| **L1** | `code-engineer` | `test-builder`, `modular-coder`, `tech-researcher`, `health-auditor` | `L1_SCHEMAS["code-engineer"]` | Code & tests |
| **L1** | `qa-auditor` | `dynamic-tester`, `health-auditor` | `L1_SCHEMAS["qa-auditor"]` | Audit logs & test verification |
| **L1** | `product-lead` | `requirements-analyst`, `tech-researcher` | Direct / Plan artifacts | `docs/plans/*.md` only |
| **L1** | `sre-operator` | `risk-evaluator` | `L1_SCHEMAS["sre-operator"]` | Operational infrastructure |
| **L2** | `schema-designer`| None (`invoke_subagent` forbidden) | `LEAF_SCHEMAS["schema-designer"]` | `docs/` (`.md`, `.dbml`, `.sql`, `.html`) |
| **L2** | `modular-coder` | None (`invoke_subagent` forbidden) | `LEAF_SCHEMAS["modular-coder"]` | Source code files (<400L) |
| **L2** | `test-builder`  | None (`invoke_subagent` forbidden) | `LEAF_SCHEMAS["test-builder"]` | `tests/*` only (<400L) |
| **L2** | `tech-researcher`| None (`invoke_subagent` forbidden) | `LEAF_SCHEMAS["tech-researcher"]`| Read-only (Zero writes) |
| **L2** | `requirements-analyst`| None (`invoke_subagent` forbidden)| `LEAF_SCHEMAS["requirements-analyst"]`| `docs/` only |
| **L2** | `dynamic-tester`| None (`invoke_subagent` forbidden) | `LEAF_SCHEMAS["dynamic-tester"]` | Read-only / Test harness |
| **L2** | `health-auditor`| None (`invoke_subagent` forbidden) | `LEAF_SCHEMAS["health-auditor"]` | Read-only (Zero writes) |
| **L2** | `risk-evaluator`| None (`invoke_subagent` forbidden) | `LEAF_SCHEMAS["risk-evaluator"]` | Read-only (Zero writes) |

---

## 3. Modular Limits and File Budgets

To eliminate context saturation, attention degradation, and God-file anti-patterns:

- **Source Code Files**: Max 400 lines (450 for TSX/frontend). Soft warning threshold at 250 lines.
- **Legacy Files (>400L)**: Maximum allowed expansion is +30 lines. Any new logic beyond 30 lines must be decomposed into dedicated modular components.
- **Technical Specs & Contracts**: Max 250 lines per document under `docs/`.
- **AST Density Constraints**: Maximum 15 methods, 2 classes, and 8 React hooks per file.
- **Error Exception Handling**: Catch-all exceptions (`except Exception: pass`) and raw UI leakage are strictly prohibited.

---

## 4. System References

- Handoff & Turn-Yield Protocol: `rules/handoff_protocol.md`
- Subagent Schemas & Topologies: `scripts/subagent_contracts.py`
- Command Safety Interceptor: `scripts/command_safety_gate.py`
- Anti-God-File & AST Validator: `scripts/check_god_files.py`
- Unified Gate Runner: `scripts/gate_runner.py`
- State Persistence & SQLite WAL: `scripts/harness_state.py`
- Telemetry & Circuit Breaker: `scripts/telemetry_manager.py`
- Deterministic Auto-Heal: `scripts/auto_heal.py`
