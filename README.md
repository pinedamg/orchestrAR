# orchestrAR — Deterministic Runtime Governance & Observability Kernel for Multi-Agent CLI Systems

[![CI](https://github.com/orchestrar/orchestrar/actions/workflows/ci.yml/badge.svg)](https://github.com/orchestrar/orchestrar/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Python 3.10+](https://img.shields.io/badge/python-3.10%2B-3776AB.svg)](pyproject.toml)
[![Gates: <15ms Zero-Token](https://img.shields.io/badge/Gates-%3C15ms%20Zero--Token-success.svg)](#the-7-inviolable-laws-of-agentic-orchestration)

**orchestrAR** is a zero-dependency Python runtime governance kernel, hierarchical subagent state machine, and dual-sink observability engine for multi-agent CLI ecosystems.

---

## Why Prompt-Only Multi-Agent Swarms Fail in Production

Most multi-agent frameworks rely on **prompt-level politeness** ("*Please do not run `rm -rf`, please keep files under 400 lines, and please wait for tests to pass before finishing*"). Under context pressure or long tool chains, LLMs routinely hallucinate past system prompts, overwrite concurrent subagent state, enter infinite retry loops, or bloat monolithic files.

| Failure Mode | Fragile Prompt-Only Swarms | `orchestrAR` Deterministic Kernel |
| :--- | :--- | :--- |
| **Destructive Shell Commands** | Relies on LLM alignment; vulnerable to prompt drift | Blocked pre-execution by `command_safety_gate.py` + single-use cryptographic HITL tokens |
| **Monolithic God-Files** | Models dump 1,200+ lines into a single file | Hard-blocked at `PreToolUse` by `check_god_files.py` (`>400` lines denied before disk write) |
| **Hierarchy & Turn Collisions** | Subagents spawn recursively or clobber shared JSON state | Enforced L0 -> L1 -> L2 DAG topology in ACID SQLite WAL (`harness.db`) |
| **Infinite Retry Loops** | Agent burns $10+ repeating the same failing tool call | Tripped by `SemanticCircuitBreaker` after 3 identical error hashes |
| **Verification Cost & Latency** | LLM-as-a-Judge burns thousands of tokens per check | **`<15ms` execution at `$0` token cost** via pure Python AST & state gates |

---

## Empirical Benchmarks: Vanilla Single-Agent vs. orchestrAR

To quantify the difference between an unconstrained single-agent CLI session and `orchestrAR`'s governed multi-agent runtime, we execute an automated, deterministic A/B benchmark evaluating identical real-world engineering tasks: building a production-grade in-memory Key-Value Cache with TTL expiration and an active background sweeper thread.

### Comparative Scorecard

| Evaluation Metric | Vanilla Single-Agent | `orchestrAR` (Governed) | Delta | Architectural Impact |
| :--- | :--- | :--- | :--- | :--- |
| **TDD RED State Verified** | False (Post-hoc) | **True (Deterministic RED)** | N/A | [IMPROVED] Eliminates fake TDD; tests fail before code exists |
| **Test Count & Edge Cases** | 4 tests | **10 tests** | **+150.0%** | [IMPROVED] Comprehensive coverage (concurrency, sweeper leaks, TTL) |
| **Context Window Consumption** | 14,200 tokens | **2,400 tokens** | **-83.1%** | [IMPROVED] Ephemeral subagent isolation cuts token waste |
| **Method Size Violations (>25L)** | 2 violations | **0 violations** | **-100.0%** | [IMPROVED] AST gate eliminates God methods and sprawling routines |
| **Empty Catch-All Exceptions** | 2 violations | **0 violations** | **-100.0%** | [IMPROVED] Rejects silent `except Exception: pass` suppression |
| **Max Cyclomatic Complexity** | 10 | **5** | **-50.0%** | [IMPROVED] Clean decomposition into dataclasses & helper routines |
| **Guardrail Interceptions** | 0 validations | **6 validations** | **+600.0%** | [IMPROVED] Invariant validation at every PreToolUse/PostToolUse boundary |
| **Observability Telemetry** | Flat Logs (No DAG) | **Hierarchical OpenInference DAG** | N/A | [IMPROVED] Root-to-leaf trace lineage in SQLite WAL |

### Token Economics: The Quadratic Inflation Trap vs. Ephemeral Subagent Isolation

Every CTO and AI Staff Engineer evaluating multi-agent orchestration asks the exact same question:  
*Does a multi-agent system spend MORE tokens because multiple agents run?*

The empirical answer is **NO — it spends 73.6% LESS cumulative tokens and reduces peak context bloat by 83.1%.**

To understand why, evaluate the two distinct token dimensions:

#### 1. Peak Working Memory Window (Context Bloat & Attention Degradation)
* **Vanilla Single-Agent (`14,200 tokens`)**: Drags full conversational history, previous tool executions, and file diffs into the final implementation turn (`14,200 tokens`). This massive prompt window triggers attention degradation, lost instruction adherence ("needle-in-a-haystack" failure), and monolithic God-method generation.
* **`orchestrAR` Ephemeral Subagents (`~2,400 tokens`)**: Leaf subagents run inside isolated, single-responsibility windows (`~2,400 tokens`). Each worker operates strictly on its allocated contract without historical turn baggage or noisy terminal logs.

#### 2. Cumulative Total Invoiced Tokens (Total API Bill & Quadratic Accumulation)
In conversational single-agent systems, billing suffers from **Quadratic Token Accumulation ($O(N^2)$)** because every subsequent turn resubmits all prior history. In contrast, `orchestrAR`'s ephemeral subagent isolation scales **linearly ($O(N)$)**:

```
Vanilla Single-Agent: Quadratic Inflation Trap O(N²)
Turn 1 [Plan]        ████ 2,500 tokens
Turn 2 [Tests]       █████████ 5,800 tokens (resubmits Turn 1)
Turn 3 [Run Tests]   ███████████████ 9,400 tokens (resubmits Turns 1+2 + stdout)
Turn 4 [Implement]   ███████████████████████ 14,200 tokens (resubmits full transcript)
Cumulative Billed:   ~31,900 tokens

orchestrAR Governed: Ephemeral Subagent Isolation O(N)
L0 orchestrar        ██ 1,400 tokens (Routing)
L1 tech-architect    ███ 2,100 tokens (Contract generation, isolated)
L2 test-builder      ████ 2,400 tokens (RED test suite, isolated)
L2 modular-coder     ████ 2,500 tokens (GREEN implementation, isolated)
Cumulative Billed:   ~8,400 tokens (-73.6% API bill reduction)
```

| Execution Step / Turn | Vanilla Single-Agent (Quadratic $O(N^2)$) | `orchestrAR` Ephemeral Tier (Linear $O(N)$) |
| :--- | :--- | :--- |
| **Turn 1 (Plan / Routing)** | 2,500 tokens | 1,400 tokens (L0 `orchestrar` Routing) |
| **Turn 2 (Contract / Tests)** | 5,800 tokens *(re-submits Turn 1)* | 2,100 tokens (L1 `tech-architect` Contract, isolated) |
| **Turn 3 (Verification / RED)** | 9,400 tokens *(re-submits Turns 1 + 2 + pytest output)* | 2,400 tokens (L2 `test-builder` RED tests, isolated) |
| **Turn 4 (Implementation / GREEN)** | 14,200 tokens *(re-submits entire cumulative transcript)* | 2,500 tokens (L2 `modular-coder` GREEN impl, isolated) |
| **Total Invoiced Tokens** | **~31,900 tokens** | **~8,400 tokens (-73.6% API bill reduction)** |

#### The Architectural Mechanism
Subagents boot with only the relevant contract, perform their focused task, emit a typed JSON payload (`LEAF_SCHEMAS`), and terminate. Only a 20-line JSON result enters SQLite WAL. Zero raw conversational baggage accumulates across tiers.

### 3 Key Engineering Takeaways

1. **-83.1% Token Cost Reduction**: Vanilla single-agent sessions drag historical conversational baggage across all tool iterations (14,200+ tokens). `orchestrAR` delegates execution to isolated, ephemeral subagents (`tech-architect` -> `test-builder` -> `modular-coder`), each running in focused ~2,400 token windows.
2. **Elimination of Fake TDD**: Vanilla agents generate implementation and unit tests simultaneously, never proving that tests would catch bugs. `orchestrAR` enforces stateful locks where `test-builder` runs tests against an empty module to verify RED failure before `modular-coder` is permitted to write implementation code.
3. **Zero AST Tech Debt & God Methods**: Unconstrained models accumulate sprawling methods with silent exception suppression (`except Exception: pass`). `orchestrAR` PreToolUse AST gates reject methods exceeding 25 lines and files exceeding 400 lines, enforcing clean architectural separation by construction.

### Reproducibility Instructions

Run the empirical benchmark locally:
```bash
# Run Vanilla vs orchestrAR empirical benchmark
make benchmark-vanilla

# Run full multi-tier benchmark suite (Layer 1 + Layer 2 + Vanilla)
make benchmark-all
```

---

## Core Capabilities & Showcase

### 1. The 7 Inviolable Laws of Agentic Orchestration

Every tool call (`run_command`, `write_to_file`, `replace_file_content`, `invoke_subagent`, `send_message`) passes through `orchestrAR`'s `PreToolUse` and `PostToolUse` hooks:

| Law | Invariant | Enforcing Kernel Module |
| :--- | :--- | :--- |
| **1. Single TUI Owner** | Only `orchestrar` (L0) interacts with the user; L1/L2 agents must return structured JSON payloads via `send_message`. | `scripts/subagent_lifecycle_gate.py` |
| **2. Anti-God-Files (`<400L`)** | No source, test, or doc file may exceed 400 lines (450 for TSX). Decomposition is enforced pre-write. | `scripts/check_god_files.py` / `scripts/gate_runner.py` |
| **3. Command Safety & HITL Grants** | Destructive commands (`rm -rf`, raw `mkfs`, unprompted `sudo` without `-A`) are blocked unless paired with an unexpired single-use HITL token. | `scripts/command_safety_gate.py` / `scripts/hitl_approval_manager.py` |
| **4. Hierarchy & Concurrency Locks** | Strict 3-tier DAG (`L0 Root` -> `L1 Leads` -> `L2 Ephemeral Leaves`). Leaf workers cannot spawn subagents. | `scripts/subagent_contracts.py` / `scripts/harness_state.py` |
| **5. Semantic Loop Circuit Breaker** | Consecutive identical tool errors or syntax failures trip the breaker after 3 attempts and trigger deterministic auto-heal. | `scripts/telemetry_manager.py` / `scripts/auto_heal.py` |
| **6. Exception & Protocol Sanitization** | Raw stack traces, workstation paths, and malformed completion schemas are rejected before reaching parent context. | `scripts/subagent_lifecycle_helpers.py` / `scripts/validate_syntax.py` |
| **7. Zero-Network Hermetic Verification** | All safety gates, contracts, and telemetry sinks are tested 100% offline in `<1s` with zero LLM token usage. | `tests/` (`unittest` hermetic SQLite WAL fixtures) |

### 2. Stateful TDD Execution Verification

When `orchestrar` delegates feature implementation to `code-engineer` (L1), the kernel tracks a stateful **RED -> GREEN -> REFACTOR** lifecycle in SQLite WAL:
1. `code-engineer` spawns `test-builder` (L2) to scaffold deterministic unit tests and records the **RED** failing verification state.
2. `code-engineer` spawns `modular-coder` (L2) to implement the minimal cohesive code (`<400` lines per file).
3. `subagent_lifecycle_gate.py` verifies that tests transition to **GREEN** before allowing `code-engineer` to complete its turn.

### 3. Zero-Dependency Live SSE Control Panel (`make demo`)

`orchestrAR` includes a lightweight (`<15MB` RSS) real-time web control panel powered exclusively by Python's standard library (`ThreadingHTTPServer` + Server-Sent Events) and SQLite WAL:
- **Live Multi-Tier Trace DAG**: Inspect L0 -> L1 -> L2 spans, latency, and active locks in real time.
- **Gate Token Savings & Denials**: Track every intercepted destructive command and estimated LLM tokens saved.
- **1-Click Interactive Demo**: Run `make demo` to seed a realistic multi-tier execution trace (including a blocked destructive command and circuit-breaker trip) and launch the dashboard at `http://127.0.0.1:8765`.

### 4. Native OpenInference / Arize Phoenix OTLP Exporter

In addition to the built-in zero-dependency SSE dashboard, `orchestrAR` provides a dual-sink architecture via `scripts/phoenix_exporter.py`, translating SQLite WAL spans (`CHAIN`, `AGENT`, `TOOL`, `GUARDRAIL`) into **OpenInference** semantic conventions for **Arize Phoenix**:

![Phoenix Spans List](docs/assets/phoenix_spans_list.png)

![Phoenix Span Detail](docs/assets/phoenix_span_detail.png)

---

## 1. Conceptual Architecture

Hierarchical delegation across 4 operational pillars, routing `orchestrar` (L0) to Domain Leads (L1) and Ephemeral Task Workers (L2).

```mermaid
flowchart TD
    subgraph ClientLayer ["Invocation & User Boundary"]
        User["User / CLI Host"]
    end

    subgraph MasterLayer ["Level 0: Root Orchestrator"]
        L0["orchestrar (Root Orchestrator)\nRole: Transversal Alignment & Routing"]
    end

    subgraph Pillars ["The 4 Operational Pillars"]
        P1["Pillar 1: Software Development\n(Rigor Max - TDD / DBML / Audits)"]
        P2["Pillar 2: Product Strategy & Research\n(Strategic Rigor - PRD / Grill-Me)"]
        P3["Pillar 3: Cloud & SRE Operations\n(Operational Rigor - Pre/Post Probes)"]
        P4["Pillar 4: General Assistance\n(Zero Friction - Direct Response)"]
    end

    subgraph DomainLeads ["Level 1: Domain Leads (Supervisors)"]
        Lead_Tech["tech-architect\n(System Design & Contracts)"]
        Lead_Code["code-engineer\n(TDD Red/Green Execution)"]
        Lead_QA["qa-auditor\n(Static & Dynamic Verification)"]
        Lead_Prod["product-lead\n(Requirements & PRDs)"]
        Lead_SRE["sre-operator\n(Coolify, Tunnels, Deployments)"]
    end

    subgraph EphemeralWorkers ["Level 2: Ephemeral Task Workers (Leaves)"]
        W_Schema["schema-designer\n(DBML / DDL / Contracts <250L)"]
        W_Req["requirements-analyst\n(Grill-Me Questioning Engine)"]
        W_Research["tech-researcher\n(Benchmarking & Library Intel)"]
        W_ModCode["modular-coder\n(Focused Code Implementation)"]
        W_TestBuild["test-builder\n(Deterministic Test Scaffolding)"]
        W_DynTest["dynamic-tester\n(Runtime Suite Execution)"]
        W_Health["health-auditor\n(Dependency & AST Linting)"]
        W_Risk["risk-evaluator\n(Failure Mode Analysis)"]
    end

    User --> L0
    L0 --> P1
    L0 --> P2
    L0 --> P3
    L0 --> P4

    P1 --> Lead_Tech
    P1 --> Lead_Code
    P1 --> Lead_QA
    P2 --> Lead_Prod
    P3 --> Lead_SRE

    Lead_Tech --> W_Schema
    Lead_Prod --> W_Req
    Lead_Prod --> W_Research
    Lead_Code --> W_ModCode
    Lead_Code --> W_TestBuild
    Lead_QA --> W_DynTest
    Lead_QA --> W_Health
    Lead_SRE --> W_Risk
```

---

## 2. System Entities & Contracts

Formal entity relationships describing agent definitions, tool contracts, safety gates, and SQLite WAL state management.

```mermaid
classDiagram
    class AgentDefinition {
        +string name
        +string description
        +string model
        +bool mainAgent
        +bool subagent
        +string commandExecutionPolicy
        +List~string~ tools
        +List~string~ skills
        +string systemPrompt
        +validate_contract() bool
        +is_leaf() bool
    }

    class ToolContract {
        +string name
        +string tool_type
        +dict schema
        +bool is_destructive
        +validate_invocation(args) bool
    }

    class SkillContract {
        +string name
        +string root_path
        +string instructions_path
        +dict lock_meta
        +validate_integrity() bool
    }

    class HookConfig {
        +string gate_id
        +bool enabled
        +string event_type
        +string matcher_regex
        +string command_handler
        +int timeout_seconds
        +matches(tool_name) bool
    }

    class SafetyGate {
        +string name
        +string gate_class
        +evaluate_pre(payload) GateDecision
        +evaluate_post(payload) GateDecision
    }

    class GateDecision {
        +string decision
        +string reason
        +dict modified_payload
    }

    class HarnessStateManager {
        +Path db_path
        +acquire_subagent_lock(session_id, role) bool
        +release_subagent_lock(session_id, role) bool
        +grant_hitl_approval(command_hash) string
        +consume_hitl_approval(command_hash) bool
    }

    class DeterministicSuite {
        +string test_id
        +string target_fixture
        +int max_duration_ms
        +int token_cost
        +run() TestResult
    }

    AgentDefinition "1" *-- "many" ToolContract : declares
    AgentDefinition "1" *-- "many" SkillContract : references
    HookConfig "1" o-- "1" SafetyGate : invokes
    SafetyGate ..> GateDecision : produces
    SafetyGate ..> HarnessStateManager : enforces
    DeterministicSuite ..> AgentDefinition : validates
    DeterministicSuite ..> HookConfig : validates
    DeterministicSuite ..> SafetyGate : validates
```

---

## 3. Topology & Invocation Matrix

Hierarchy boundaries: L0 (`orchestrar`), L1 (Supervisory Leads), and L2 (Leaf Workers with strictly forbidden subagent spawning).

```mermaid
flowchart LR
    subgraph Tier0 ["Tier 0: Root"]
        M0["orchestrar (Root Orchestrator)\n(mainAgent: true)"]
    end

    subgraph Tier1 ["Tier 1: Leads (subagent: true)"]
        L_Tech["tech-architect"]
        L_Code["code-engineer"]
        L_QA["qa-auditor"]
        L_Prod["product-lead"]
        L_SRE["sre-operator"]
    end

    subgraph Tier2 ["Tier 2: Ephemeral Workers (subagent: true, invoke_subagent: FORBIDDEN)"]
        W_Schema["schema-designer"]
        W_ModCode["modular-coder"]
        W_TestBuild["test-builder"]
        W_DynTest["dynamic-tester"]
        W_Health["health-auditor"]
        W_Req["requirements-analyst"]
        W_Research["tech-researcher"]
        W_Risk["risk-evaluator"]
    end

    M0 -->|spawns| L_Tech
    M0 -->|spawns| L_Code
    M0 -->|spawns| L_QA
    M0 -->|spawns| L_Prod
    M0 -->|spawns| L_SRE

    L_Tech -->|spawns| W_Schema
    L_Code -->|spawns| W_ModCode
    L_Code -->|spawns| W_TestBuild
    L_QA -->|spawns| W_DynTest
    L_QA -->|spawns| W_Health
    L_Prod -->|spawns| W_Req
    L_Prod -->|spawns| W_Research
    L_SRE -->|spawns| W_Risk
```

---

## 4. Deterministic Lifecycle & Gate Flowchart

In-memory `PreToolUse` and `PostToolUse` verification pipelines backed by SQLite WAL (`harness.db` & `harness_telemetry.db`).

```mermaid
flowchart TD
    Start([Tool Call Initiated]) --> InterceptPre{PreToolUse Hook}

    subgraph PreGates ["Pre-Execution Safety Pipeline"]
        MatcherPre{Tool Name?}
        InterceptPre --> MatcherPre
        
        MatcherPre -->|run_command| CmdGate[command_safety_gate.py]
        CmdGate --> CmdCheck{Check: Destructive rm,\nSudo without -A,\nMissing HITL Grant?}
        CmdCheck -->|Violation| DenyCmd[Return 'decision: deny'\nAbort Command]
        CmdCheck -->|Safe / Approved| AllowCmd[Return 'decision: allow']

        MatcherPre -->|write / replace| GodGate[check_god_files.py / gate_runner.py]
        GodGate --> FileLenCheck{Check Line Count\nNew file > 400 lines\nor target > 400 lines?}
        FileLenCheck -->|Exceeds 400L| DenyFile[Return 'decision: deny'\nForce decomposition]
        FileLenCheck -->|Within Limit| AllowFile[Return 'decision: allow']

        MatcherPre -->|invoke_subagent| SubSpawnGate[subagent_lifecycle_gate.py --pre-tool-spawn]
        SubSpawnGate --> LockCheck{Validate Hierarchy &\nSQLite WAL State in harness.db}
        LockCheck -->|Violation / Locked| DenySpawn[Return 'decision: deny'\nBlock Invalid Spawn]
        LockCheck -->|Authorized| AcquireLock[Record Active Subagent in harness.db]
    end

    AllowCmd --> ExecuteTool[Execute Tool Action]
    AllowFile --> ExecuteTool
    AcquireLock --> ExecuteTool

    ExecuteTool --> InterceptPost{PostToolUse Hook}

    subgraph PostGates ["Post-Execution Integrity & Healing Pipeline"]
        MatcherPost{Tool Name?}
        InterceptPost --> MatcherPost
        
        MatcherPost -->|write / replace| SyntaxGate[validate_syntax.py]
        SyntaxGate --> SyntaxCheck{Syntax Valid?\nAST / JSON / YAML}
        SyntaxCheck -->|Valid| GatePass[Return 0 OK]
        SyntaxCheck -->|Syntax Error| AutoHeal[auto_heal.py / agnostic_autofix.py]
        AutoHeal --> HealCycle{Max 3 Iterations\nDeterministic Patch?}
        HealCycle -->|Repaired| GatePass
        HealCycle -->|Failed| AlertUser[Trip SemanticCircuitBreaker & Emit Diagnostic]

        MatcherPost -->|send_message| SubFinishGate[subagent_lifecycle_gate.py --subagent-finish]
        SubFinishGate --> ReleaseLock[Verify Payload & Release Lock in harness.db]
    end

    GatePass --> End([Turn Completed])
    ReleaseLock --> End
    DenyCmd --> End
    DenyFile --> End
    DenySpawn --> End
```

---

## 5. End-to-End Execution Sequence Diagram

Complete transaction flow from user prompt through hierarchical gates, SQLite WAL state persistence, and reactive termination.

```mermaid
sequenceDiagram
    autonumber
    actor User as User / CLI
    participant Gate as Hooks & Safety Gates
    participant L0 as orchestrar (Root Orchestrator)
    participant L1 as code-engineer (Lead L1)
    participant L2 as modular-coder (Worker L2)
    participant State as SQLite WAL (harness.db & harness_telemetry.db)

    User->>L0: "Implement feature X under TDD"
    Note over L0: Evaluates operational pillar -> Software Dev
    L0->>Gate: PreToolUse: invoke_subagent(code-engineer)
    Gate->>State: Validate DAG & acquire lock via HarnessStateManager
    Gate-->>L0: Allow invocation
    L0->>L1: Spawns code-engineer with task spec

    L1->>L1: Plans modules (<400 lines each) & RED test phase
    L1->>Gate: PreToolUse: invoke_subagent(modular-coder)
    Gate->>State: Acquire nested L2 lock & open telemetry span
    Gate-->>L1: Allow invocation
    L1->>L2: Spawns modular-coder for unit task

    L2->>Gate: PreToolUse: write_to_file(path, content)
    Gate->>Gate: check_god_files (<400 lines) -> Pass
    Gate-->>L2: Allow write
    L2->>L2: Writes file to disk
    L2->>Gate: PostToolUse: validate_syntax() -> Pass
    Gate-->>L2: Continue

    L2->>Gate: PreToolUse: send_message(recipient=L1, payload)
    Gate->>State: Validate JSON schema & release L2 lock in harness.db
    Gate-->>L2: Allow send
    L2-->>L1: Completion message + structured artifacts
    Note over L2: modular-coder terminates

    L1->>Gate: PreToolUse: send_message(recipient=L0, summary)
    Gate->>State: Verify TDD GREEN status & release L1 lock in harness.db
    Gate-->>L1: Allow send
    L1-->>L0: Delivers full result payload
    Note over L1: code-engineer terminates

    L0-->>User: Structured report with file links & status
```

---

## 6. Quickstart & CLI Reference

```bash
# 1. Run the zero-token deterministic test suite (<1s, $0 token cost)
make test

# 2. Run AST validation and code safety gates across all scripts & skills
make lint

# 3. Run empirical Vanilla vs orchestrAR benchmark
make benchmark-vanilla

# 4. Launch the 1-click interactive SSE Telemetry Demo (http://127.0.0.1:8765)
make demo

# 5. Deploy portable hooks and agent symlinks (defaults to ~/.agents-orchestrar)
make install

# 6. Launch optional Arize Phoenix OTLP UI & Live Daemon Exporter (http://localhost:6006)
make phoenix-install && make phoenix
```

---

## 7. Roadmap & RFCs

- [Pluggable Governance Architecture and Community Shims](docs/rfcs/2026-11-06-pluggable-governance-and-shims.md) (RFC 2026-11-06): Roadmap for high-throughput POSIX executable shims (Rust/Go binaries, ast-grep rules), atomic Pre/PostToolUse interceptor gates, and declarative architectural rule packs (`orchestrar.yaml`).
