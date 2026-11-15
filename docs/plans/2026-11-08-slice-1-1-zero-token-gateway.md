---
id: slice-1-1-zero-token-gateway
title: Slice 1.1 - Zero-Token Heuristics Gateway & Fast-Path Classifier
status: pending
created: 2026-11-08
type: architecture-contract
---

# Slice 1.1: Zero-Token Heuristics Gateway & Fast-Path Classifier

Fast-path deterministic router for user inputs. Evaluates pure syntax, regex, and exact prefixes to bypass LLM inference with $<5\text{ms}$ latency and $\$0$ token cost. Escalates ambiguous intent to L0 tier.

```mermaid
flowchart TD
    UserPrompt([User Input Prompt]) --> Normalize[Normalize & Strip Whitespace]
    Normalize --> ExactMatch{Exact Match Rule?}
    ExactMatch -- Yes --> FastPath[FastPath Match]
    ExactMatch -- No --> RegexMatch{Regex Pattern Match?}
    RegexMatch -- Yes --> FastPath
    RegexMatch -- No --> PrefixMatch{Command Prefix?}
    PrefixMatch -- Yes --> FastPath
    PrefixMatch -- No --> Escalate[Escalate to L0 Intent Classifier]
    FastPath --> GenResult[Generate HeuristicMatchResult bypass=True tokens=0]
    Escalate --> FallbackResult[Generate HeuristicMatchResult bypass=False]
```

```mermaid
sequenceDiagram
    autonumber
    actor U as User
    participant GW as ZeroTokenGateway
    participant L0 as L0 Classifier (LLM)
    participant H as Direct Command Handler

    U->>GW: evaluate(prompt)
    alt Deterministic rule matched (<5ms)
        GW->>H: execute(action, args)
        H-->>GW: result
        GW-->>U: Direct Response (0 tokens, latency < 5ms)
    else Fallback / Ambiguous intent
        GW->>L0: escalate(prompt)
        L0-->>U: Model Inference Pipeline
    end
```

## Module & Interfaces

Target module: `orchestrar/core/heuristics_gateway.py`

### Type Definitions

```python
from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Callable, Dict, List, Optional, Pattern

class MatchType(str, Enum):
    EXACT = "exact"
    PREFIX = "prefix"
    REGEX = "regex"

@dataclass(frozen=True)
class HeuristicRule:
    rule_id: str
    match_type: MatchType
    pattern: str | Pattern[str]
    action: str
    handler: Optional[Callable[..., Any]] = None
    description: str = ""
    extract_args: bool = False

@dataclass(frozen=True)
class HeuristicMatchResult:
    bypass_llm: bool
    action: Optional[str] = None
    handler: Optional[Callable[..., Any]] = None
    args: Dict[str, Any] = field(default_factory=dict)
    matched_rule_id: Optional[str] = None
    latency_budget_ms: float = 5.0
    latency_actual_ms: float = 0.0
    tokens_used: int = 0
```

### Core Interface

```python
class ZeroTokenGateway:
    def __init__(self, custom_rules: Optional[List[HeuristicRule]] = None) -> None:
        """Register built-in deterministic rules and optional extensions."""
        ...

    def evaluate(self, prompt: str) -> HeuristicMatchResult:
        """Classify prompt in <5ms. Returns bypass_llm=True on deterministic hit."""
        ...

    def register_rule(self, rule: HeuristicRule) -> None:
        """Add new deterministic rule to routing table."""
        ...
```

## Deterministic Rule Table

| Rule ID | Type | Match Pattern | Action Target | Args Extracted |
|---|---|---|---|---|
| `cmd_git_status` | EXACT | `status`, `git status`, `gs` | `vcs.status` | None |
| `cmd_git_diff` | PREFIX | `git diff`, `diff` | `vcs.diff` | `flags: str` |
| `cmd_test` | PREFIX | `test`, `pytest`, `verify` | `ci.run_tests` | `target: str` |
| `cmd_plans` | EXACT | `plans`, `list plans` | `planner.list` | None |
| `cmd_introspect_agents` | EXACT | `list agents`, `agents`, `ps` | `orchestrar.agents` | None |
| `cmd_doctor` | EXACT | `doctor`, `health`, `check` | `sys.doctor` | None |
| `cmd_help` | PREFIX | `help`, `man`, `?` | `sys.help` | `topic: str` |
| `cmd_shell_prefix` | PREFIX | `!`, `$` | `shell.direct_exec` | `command: str` |

## Non-Functional Requirements & Budget

1. **Latency Ceiling**: Execution time of `ZeroTokenGateway.evaluate()` MUST NOT exceed `5.0ms` (P99 $< 2.0\text{ms}$).
2. **Token Economy**: `tokens_used` MUST BE strictly `0` whenever `bypass_llm == True`.
3. **Allocation / GC Zero-Waste**: Regex patterns pre-compiled at gateway initialization.
4. **Safety Boundary**: Shell prefix commands require explicit permission flags downstream.

## RED Test Specification (`tests/unit/test_heuristics_gateway.py`)

Target test assertions for Test-Builder:

1. **Exact Matches**:
   - Input: `"status"`, `"  git status  "` -> `bypass_llm=True`, `action="vcs.status"`, `tokens_used=0`.
   - Input: `"doctor"`, `"list agents"` -> `bypass_llm=True`, matched rule IDs verified.
2. **Prefix & Argument Parsing**:
   - Input: `"test tests/unit/test_gateway.py -v"` -> `action="ci.run_tests"`, `args={"target": "tests/unit/test_gateway.py -v"}`.
   - Input: `"!ls -la"` -> `action="shell.direct_exec"`, `args={"command": "ls -la"}`.
3. **LLM Escalation (Negatives)**:
   - Input: `"please refactor heuristics gateway to be faster"` -> `bypass_llm=False`, `action=None`, `tokens_used=0`.
   - Input: `"status of the project deployment pipeline"` -> `bypass_llm=False` (ambiguous natural query).
4. **Latency Benchmark**:
   - `10,000` mixed evaluations execute within $\le 50\text{ms}$ cumulative (average $< 0.05\text{ms}$ per evaluation).
