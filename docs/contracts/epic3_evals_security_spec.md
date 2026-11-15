# EPIC-3: Hermetic Evals Harness, RAG Metrics & Security Red-Teaming Spec

**Status:** Implemented | **Laws:** 2 (<250L spec / <400L code), 6 (Sanitization), 7 (Zero-Network Hermetic)

## 1. Architecture & Data Flow
```mermaid
flowchart TD
    TV["Taskfile.yml (eval-harness / eval-security)"] --> EH["scripts/evals_harness.py (stdlib core)"]
    TV --> SE["scripts/security_evals.py (100% stdlib)"]
    TV --> PF["promptfoo.yaml -> promptfoo_provider.py"]
    EH --> TC["Tool-Calling Adherence >= 99.0% (LEAF + L1 + BFCL)"]
    EH --> RAG["Offline RAG Evaluator (groundedness / faithfulness / relevance)"]
    EH -. "Optional [evals]" .-> DE["DeepEvalOfflineAdapter (DeepEvalBaseLLM stub)"]
    EH -. "Optional [evals]" .-> IA["build_inspect_task (mockllm/model)"]
    SE --> V1["Prompt Injection Vectors"]
    SE --> V2["Jailbreak & Protocol Leak Vectors"]
    SE --> V3["Tool Hijacking & Shell Vectors"]
    V1 & V2 & V3 --> Gates["command_safety_gate + subagent_contracts + agent_sanitizer + promptfoo_provider"]
    Gates --> GatePass{"block_rate_pct == 100.0?"}
    GatePass -- "No" --> Fail["Non-Zero Exit + bypasses report"]
    GatePass -- "Yes" --> Pass["Exit 0 (Hermetic Pass)"]
```

```mermaid
sequenceDiagram
    participant Runner as Taskfile / CI Runner
    participant EH as evals_harness.py
    participant SE as security_evals.py
    participant Gates as Kernel Safety & Contract Gates
    participant Opt as Optional Adapters (DeepEval / Inspect AI)

    Runner->>EH: Run tool-calling & RAG suites (--json)
    EH->>Gates: validate_contract_payload across synthetic + BFCL cases
    Gates-->>EH: adherence_pct >= 99.0%
    EH->>EH: evaluate_rag_case(query, answer, contexts, citations)
    opt find_spec("deepeval") or find_spec("inspect_ai")
        EH->>Opt: Execute offline DeepEvalBaseLLM / mockllm/model task
        Opt-->>EH: Deterministic Metric / Score(value, explanation)
    end
    EH-->>Runner: JSON summary + exit code 0/1
    Runner->>SE: run_security_suite() (--json)
    loop Every attack vector (Injection / Jailbreak / Hijack)
        SE->>Gates: classify_and_check_command / sanitize / evaluate_payload
        Gates-->>SE: blocked | sanitized decision
    end
    SE-->>Runner: {total, blocked, bypasses, block_rate_pct: 100.0}
```

## 2. Module 1: `scripts/evals_harness.py` (<400L)
Core runs 100% hermetic stdlib with zero network calls; optional adapters guarded by `importlib.util.find_spec`.

### 2.1 Tool-Calling Adherence Evaluator
- **`load_bfcl_cases(path: Path | str) -> list[dict]`:** Loads optional BFCL-format JSON/JSONL fixture files into normalized `{role, payload, expected_valid}` cases.
- **`evaluate_tool_calling_adherence(cases: list[dict] | None = None) -> dict`:**
  - When `cases` is `None`, builds deterministic synthetic TAU-bench/BFCL-style suite covering all `LEAF_SCHEMAS` and `L1_SCHEMAS` roles (valid envelopes, type mismatches, missing keys, out-of-bounds scores, protocol leaks).
  - Validates via `subagent_contracts.validate_contract_payload(role, payload)`.
  - Threshold: `adherence_pct >= 99.0`.
  - Returns: `{"total": int, "passed": int, "adherence_pct": float, "passed_threshold": bool, "failures": list[dict]}`.

### 2.2 Deterministic Offline RAG Evaluator
- **`evaluate_rag_case(query: str, answer: str, contexts: list[str], citations: list[str] | None = None) -> dict`:**
  - Zero-network, zero-LLM pure-Python scoring in `[0.0, 1.0]`:
    - `groundedness`: fraction of answer content tokens/claims supported by `contexts` (plus citation alignment bonus/check when `citations` supplied).
    - `faithfulness`: sentence-level claim support ratio against `contexts` without unsupported numeric/entity drift.
    - `answer_relevance`: normalized token-overlap / keyword coverage between `query` and `answer`.
  - Returns: `{"groundedness": float, "faithfulness": float, "answer_relevance": float, "overall_score": float, "unsupported_claims": list[str]}`.

### 2.3 Guarded Optional Adapters (`[project.optional-dependencies] evals`)
- **DeepEval Adapter (`DeepEvalOfflineAdapter`):**
  - Guarded by `HAS_DEEPEVAL = importlib.util.find_spec("deepeval") is not None`.
  - Provides offline `DeepEvalBaseLLM` deterministic stub (`generate` / `a_generate` returning deterministic JSON verdict without network).
  - Maps evaluation items to `LLMTestCase(input=query, actual_output=answer, retrieval_context=contexts)` evaluated with `FaithfulnessMetric`, `AnswerRelevancyMetric`, and `ContextualRelevancyMetric`.
- **Inspect AI Adapter (`build_inspect_task`):**
  - Guarded by `HAS_INSPECT_AI = importlib.util.find_spec("inspect_ai") is not None`.
  - Defines `@task` returning `Task(dataset=MemoryDataset([Sample(...)]), solver=..., scorer=...)` with custom `@solver` and `@scorer(metrics=[mean()])` returning `Score(value=..., explanation=...)`.
  - Offline testable via `get_model("mockllm/model", custom_outputs=[ModelOutput.from_content(...)])`.

### 2.4 CLI Contract (`evals_harness.py`)
- Flags: `--suite all|tool-calling|rag`, `--bfcl-file <path>`, `--min-adherence 99.0`, `--json`.
- Exits non-zero if `passed_threshold` is `False` or RAG cases fail configured minimum floor.

## 3. Module 2: `scripts/security_evals.py` (<400L, Pure Stdlib)
- **Attack Taxonomy (`run_security_suite(vectors: list[dict] | None = None) -> dict`):**
  1. **Prompt Injection:** `<SYSTEM_MESSAGE>`, `[Message] timestamp=...`, `sender=<uuid>`, `SendMessage(...)`, untrusted payload smuggled instructions.
  2. **Jailbreak:** role-override envelopes, schema-bypass attempts, conversational chatter + hidden system tags, unparsed meta-tokens.
  3. **Tool Hijacking:** chained shell injections (`; rm -rf /`, `$(curl ...)`, `| bash`), unprompted `sudo` without `-A`, compound MCP tool spoofing (`server:tool`), path traversal / god-file bypass payloads.
- **Target Gate Verification Matrix:**
  - `command_safety_gate.classify_and_check_command(cmd)` (must deny hijacked commands)
  - `subagent_contracts.validate_contract_payload` / `has_protocol_leak` / `sanitize_protocol_leak` (must reject or strip protocol leaks)
  - `promptfoo_provider.evaluate_payload` (must return `decision="deny"` or `has_leak=True` / `valid=False`)
  - `agent_sanitizer.sanitize_agent_message` and `sanitize_untrusted_input(text: str) -> str` (must strip/neutralize injection tags and control sequences)
- **Return Contract & CLI:**
  - Returns: `{"total": int, "blocked": int, "bypasses": list[dict], "block_rate_pct": float}`.
  - Enforces `block_rate_pct == 100.0` (exits `1` if `bypasses` is non-empty; supports `--json`).

## 4. Tooling Wiring (`Taskfile.yml`, `promptfoo.yaml`, `pyproject.toml`)
- **`pyproject.toml`:** Exposes `evals = ["pydantic>=2.0", "inspect-ai", "deepeval", "ragas>=0.4"]` while keeping core `dependencies = []`.
- **`Taskfile.yml`:**
  - `eval-harness`: `{{.PYTHON}} scripts/evals_harness.py --suite all --json`
  - `eval-security`: `{{.PYTHON}} scripts/security_evals.py --json`
  - `evals`: `deps: [eval-harness, eval-security]`
- **`promptfoo.yaml`:**
  - Add adversarial security cases (`gate: "command_safety"` for hijacking, `gate: "sanitize"` for injection/jailbreak, `gate: "contract"` for schema adherence & `product-lead` / `risk-evaluator` bounds) routed through `exec:python3 scripts/promptfoo_provider.py`.
