# EPIC-4: Latency Optimization, Prefix KV Cache & Semantic Non-Convergence Spec

**Status:** Implemented | **Laws:** 2 (<250L), 4 (SQLite WAL), 7 (Zero-Network Hermetic)
**Targets:** `scripts/prefix_cache.py` (new), `scripts/semantic_circuit_breaker.py`, `scripts/telemetry_manager.py`, `scripts/benchmark_ab_runner.py`

## 1. Scope & DoD Targets (EPIC-4)
- **Zero Infinite Loops:** Guarantee circuit-breaker trip within max 3 redundant attempts (`max_consecutive_failures=2`, tripping on attempt #3) across repetitive prompts, redundant tool calls, and semantic non-convergence.
- **Prefix KV Cache Hit Ratio >75%:** Maximize immutable prompt prefix reuse across multi-turn sessions via deterministic canonical framing and SHA-256 fingerprinting.
- **Hermetic Execution (Law 7):** Zero external LLM or network calls in both prefix caching and semantic similarity evaluation; all state persisted in SQLite WAL via `HarnessTelemetryManager`.

## 2. Existing Baseline & Gap Analysis
| Component | Current Baseline | Identified Gap | EPIC-4 Target |
| :--- | :--- | :--- | :--- |
| `scripts/semantic_circuit_breaker.py` (63L) | Hashes normalized prompt (`repetitive_prompt`) via `compute_normalized_hash`. | Misses rephrased prompts making zero progress (`semantic_non_convergence`) and identical tool+args loops (`redundant_tool_call`). | Add 3-shingle Jaccard similarity (`>=0.80`), `state_digest`, `tool_sig`, and `dead_letter_spans` emission. |
| `scripts/telemetry_manager.py` (110L) | SQLite WAL tables: `tool_executions`, `circuit_breaker_events`, `circuit_breaker_attempts`, `dead_letter_spans`. | Lacks `prefix_cache_events` table and `state_digest` column on `circuit_breaker_attempts`. | Add `prefix_cache_events` DDL + index, `ring_prune` inclusion, and safe `PRAGMA table_info` migration. |
| `scripts/prefix_cache.py` | Does not exist. | No separation of static constitution/schemas from volatile turn context. | Implement `CanonicalPromptFrame`, `compute_prefix_fingerprint`, and `PrefixCacheManager`. |
| `scripts/harness_state.py` & `scripts/rtk_task_policy.py` | Manage session locks, budgets, and RTK task routing. | No prefix-cache telemetry hook or non-convergence escalation signal. | Consume `PrefixCacheManager` & `evaluate_progress` outputs without duplicating state logic. |

## 3. Architecture & Data Flow
```mermaid
flowchart TD
    Req["Turn Request (session_id, role, static, dynamic, tool_sig, state_digest)"] --> Frame["CanonicalPromptFrame: Strip volatile tokens from static_prefix"]
    Frame --> Hash["compute_prefix_fingerprint -> SHA-256 prefix_hash"]
    Hash --> Lookup{"PrefixCacheManager: Valid entry in prefix_cache_events (TTL)?"}
    Lookup -- "Hit" --> HitRec["Record cache_hit=1, emit telemetry"]
    Lookup -- "Miss" --> MissRec["Record cache_hit=0, emit telemetry"]
    HitRec & MissRec --> Breaker["SemanticCircuitBreaker.evaluate_progress"]
    Breaker --> Check{"Attempt #3? (norm_hash OR tool_sig OR state_digest + Jaccard>=0.80)"}
    Check -- "No" --> Allow["Insert circuit_breaker_attempts -> Allow Execution"]
    Check -- "Yes" --> Trip["Insert circuit_breaker_events + dead_letter_spans -> Halt & Escalate"]
```

```mermaid
sequenceDiagram
    participant Caller as L0/L1 Caller
    participant PC as PrefixCacheManager
    participant CB as SemanticCircuitBreaker
    participant DB as HarnessTelemetryManager (SQLite WAL)

    Caller->>PC: frame_and_evaluate(sess, role, static, dynamic)
    PC->>DB: SELECT prefix_cache_events WHERE prefix_hash & TTL
    DB-->>PC: Miss (Turn 1) / Hit (Turns 2-3)
    PC->>DB: INSERT INTO prefix_cache_events
    PC-->>Caller: {prefix_hash, cache_hit, hit_ratio, formatted_prompt}
    loop Attempts 1..3 (Rephrased prompt, unchanged state_digest)
        Caller->>CB: evaluate_progress(sess, prompt_i, state_digest, tool_sig)
        CB->>DB: Query recent circuit_breaker_attempts (window_seconds=300)
        alt prior_count < 2
            CB->>DB: INSERT INTO circuit_breaker_attempts (state_digest)
            CB-->>Caller: {allowed: true, tripped: false}
        else prior_count >= 2 AND (Jaccard >= 0.80 AND state_digest unchanged)
            CB->>DB: INSERT INTO circuit_breaker_events + dead_letter_spans
            CB-->>Caller: {allowed: false, tripped: true, breaker_type: "semantic_non_convergence"}
        end
    end
```

## 4. Module 1: `scripts/prefix_cache.py` (<400L)
- **`CanonicalPromptFrame`**: Splits prompt inputs into:
  - `static_prefix`: role constitution, sorted canonical tool schemas, pinned workspace rules. Deterministically strips/rejects volatile tokens (ISO timestamps, `[timestamp:...]`, UUIDs, ephemeral `/tmp/` or `/var/` paths) before hashing.
  - `dynamic_suffix`: `session_id`, `turn_index`, active file diffs, user query, transient tool output.
- **`compute_prefix_fingerprint(static_sections: dict | list | str) -> str`**:
  - Serializes `dict`/`list` with `json.dumps(..., sort_keys=True, ensure_ascii=False, separators=(",", ":"))`; normalizes `\r\n` to `\n` for `str`. Returns lowercase SHA-256 hex digest.
- **`PrefixCacheManager(db_path: Optional[Path | str] = None, ttl_seconds: float = 3600.0)`**:
  - Composes `HarnessTelemetryManager(db_path=db_path)` for WAL persistence.
  - `frame_and_evaluate(session_id: str, role: str, static_sections: Any, dynamic_sections: Any) -> dict`:
    1. Builds `CanonicalPromptFrame` and computes `prefix_hash`.
    2. Checks `prefix_cache_events` for `(session_id, prefix_hash)` within `now - ttl_seconds` (`cache_hit = True` if found, else `False`).
    3. Estimates tokens deterministically (`max(1, len(text) // 4)`) for `prefix_tokens_est` and `suffix_tokens_est`.
    4. Inserts row into `prefix_cache_events` and returns:
       `{"prefix_hash": str, "cache_hit": bool, "prefix_tokens_est": int, "suffix_tokens_est": int, "hit_ratio": float, "formatted_prompt": str}`.
  - `get_metrics(session_id: Optional[str] = None) -> dict`:
    - Aggregates `prefix_cache_events` (filtered by `session_id` if provided) and returns:
      `{"total_requests": int, "cache_hits": int, "cache_misses": int, "hit_ratio": float, "cached_token_ratio": float}`.

## 5. Module 2: Semantic Non-Convergence Hardening
Extends `scripts/semantic_circuit_breaker.py` (preserving existing `compute_normalized_hash` and `record_and_evaluate` API for backward compatibility):
- **`compute_shingle_similarity(a: str, b: str, k: int = 3) -> float`**:
  - Pure-Python zero-network 3-shingle (3-word / character-normalized token n-gram) Jaccard similarity: `|S(a) & S(b)| / |S(a) | S(b)|`. Returns `1.0` if both normalized strings are empty, `0.0` if only one is empty.
- **`evaluate_progress(session_id: str, prompt: str, state_digest: str = "", tool_sig: str = "", window_seconds: float = 300.0) -> dict`**:
  - Queries `circuit_breaker_attempts` within `now - window_seconds`.
  - Trips on attempt #3 (`prior_count >= self.max_consecutive_failures`, default `2`) if ANY condition holds:
    1. `repetitive_prompt`: identical `normalized_hash` seen `>= 2` prior times.
    2. `redundant_tool_call`: non-empty `tool_sig` identical across `>= 2` prior attempts.
    3. `semantic_non_convergence`: non-empty `state_digest` unchanged across `>= 2` prior attempts AND `compute_shingle_similarity(prompt, prior_prompt) >= 0.80` for the consecutive turns.
  - On trip: inserts into `circuit_breaker_events` (`breaker_type` in `repetitive_prompt | redundant_tool_call | semantic_non_convergence`, `action_taken='tripped'`) AND inserts a diagnostic span into `dead_letter_spans` (`failure_code=breaker_type`, `details_json` with `state_digest`, `tool_sig`, `similarity`).

## 6. SQLite WAL Schema Additions (`scripts/telemetry_manager.py`)
Add to `HarnessTelemetryManager._init_db()` and include `"prefix_cache_events"` in `ring_prune()` table tuple:
```sql
CREATE TABLE IF NOT EXISTS prefix_cache_events (
    event_id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    role TEXT NOT NULL,
    prefix_hash TEXT NOT NULL,
    cache_hit INTEGER NOT NULL DEFAULT 0,
    prefix_tokens_est INTEGER NOT NULL DEFAULT 0,
    suffix_tokens_est INTEGER NOT NULL DEFAULT 0,
    created_at REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_prefix_cache_lookup
    ON prefix_cache_events (session_id, prefix_hash, created_at);
```
Safe idempotent column migration for `circuit_breaker_attempts` in `_init_db()` via `PRAGMA table_info(circuit_breaker_attempts)`:
```sql
-- Executed only if column missing from PRAGMA table_info(circuit_breaker_attempts)
ALTER TABLE circuit_breaker_attempts ADD COLUMN state_digest TEXT DEFAULT '';
ALTER TABLE circuit_breaker_attempts ADD COLUMN tool_sig TEXT DEFAULT '';
ALTER TABLE circuit_breaker_attempts ADD COLUMN prompt_text TEXT DEFAULT '';
```

## 7. Hermetic Verification Plan (Law 7)
- **Unit Tests (`<1s`, temp SQLite WAL DB, zero network):**
  - `tests/test_prefix_cache.py`: verifies volatile token stripping in `CanonicalPromptFrame`, deterministic `compute_prefix_fingerprint`, TTL miss-then-hit lifecycle, and `get_metrics()` ratios.
  - `tests/test_semantic_circuit_breaker.py`: verifies `compute_shingle_similarity` boundary (`>= 0.80`), attempt #3 trip for `repetitive_prompt`, `redundant_tool_call`, and `semantic_non_convergence`, plus `dead_letter_spans` persistence.
- **Benchmark Scenarios (`scripts/benchmark_ab_runner.py`):**
  - **S7 (`run_scenario_s7_prefix_cache`):** 10-turn canonical session with constant static constitution/tools and varying dynamic queries; asserts `hit_ratio >= 75.0%` (9/10 hits = 90%).
  - **S8 (`run_scenario_s8_semantic_non_convergence`):** 3 rephrased prompts with identical `state_digest` and Jaccard `>= 0.80`; asserts trip on attempt #3 and `dead_letter_spans` row created.

## 8. Lifecycle Wiring & L2 Fast-Lite Model Tiering

### 8.1 Runtime Lifecycle Wiring (`subagent_lifecycle_gate.py` / `subagent_lifecycle_helpers.py` / `harness_state.py`)
- **`handle_spawn` (`subagent_lifecycle_gate.py`):**
  1. Before permitting subagent dispatch, constructs `static_sections` (role constitution, canonical schema keys, workspace rules) and `dynamic_sections` (spawn prompt, `conv_id`, active targets) and calls:
     `PrefixCacheManager().frame_and_evaluate(conv_id, target_role, static_sections, dynamic_sections)`
     to compute `prefix_hash` and persist `prefix_cache_events` hit/miss telemetry (attaching `prefix_hash` and `cache_hit` to lock metadata / span context).
  2. Calls `SemanticCircuitBreaker().evaluate_progress(conv_id, prompt, state_digest=state_digest, tool_sig=f"spawn:{target_role}")`; if `allowed` is `False` (`tripped == True`), returns `{"decision": "deny", "reason": ...}` immediately.
- **`handle_tool_check` & `handle_subagent_finish` (`subagent_lifecycle_gate.py`):**
  - Computes deterministic `tool_sig` (e.g., `f"{tool_name}:{args_hash}"`) and `state_digest` (from active workspace/lock digest or `HarnessStateManager` checkpoint/invocation state) and calls `SemanticCircuitBreaker().evaluate_progress(conv_id, prompt_or_msg, state_digest=state_digest, tool_sig=tool_sig)`.
  - If attempt #3 trips `semantic_non_convergence`, `redundant_tool_call`, or `repetitive_prompt`, halts tool execution / finish transition with structured escalation (`dead_letter_spans` persisted).
- **Helper Delegation (`subagent_lifecycle_helpers.py` / `harness_state.py`):**
  - `check_spawn_circuit_breaker` and state-digest helpers compose `PrefixCacheManager` and `SemanticCircuitBreaker` without duplicating SQLite WAL queries inside `subagent_lifecycle_gate.py`.

### 8.2 L2 `MODEL_ROUTING_CONFIG` Fast-Lite Tiering (`scripts/subagent_contracts.py`)
- **L2 Execution & Drafting Workers** (`tech-researcher`, `schema-designer`, `requirements-analyst`, `test-builder`, `modular-coder`):
  - Replace `"inherit"` with Fast-Lite tiering:
    `{"default": os.environ.get("ORCHESTRAR_L2_MODEL", "gemini-3.8-flash-lite"), "fallback": "gemini-3.8-flash"}`
  - When `ORCHESTRAR_L2_MODEL` is unset, `get_agent_model_routing(role)` resolves `{"default": "gemini-3.8-flash-lite", "fallback": "gemini-3.8-flash"}`.
- **High-Reasoning `REVIEW_AGENTS`** (`qa-auditor`, `health-auditor`, `dynamic-tester`, `risk-evaluator`):
  - Preserve `{"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"}` unchanged to maintain audit rigor.
- **L0/L1 Orchestrators & Leads** (`orchestrar`, `product-lead`, `tech-architect`, `code-engineer`, `sre-operator`):
  - Retain `"inherit"` routing.
