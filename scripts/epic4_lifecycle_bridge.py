#!/usr/bin/env python3
"""EPIC-4 Lifecycle Bridge: Prefix KV Cache & Semantic Circuit Breaker wiring."""

import hashlib
import json
import os
import sys
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from subagent_contracts import L1_SCHEMAS, LEAF_SCHEMAS


def resolve_telemetry_db_path() -> Optional[Path]:
    """Resolves telemetry DB path from environment overrides or returns None."""
    if os.environ.get("HARNESS_TELEMETRY_DB"):
        return Path(os.environ["HARNESS_TELEMETRY_DB"])
    if os.environ.get("HARNESS_STATE_DB"):
        return Path(f"{os.environ['HARNESS_STATE_DB']}.telemetry.db")
    if os.environ.get("SUBAGENT_STATE_FILE"):
        return Path(f"{os.environ['SUBAGENT_STATE_FILE']}.telemetry.db")
    return None


def compute_state_digest(sm: Any, conv_id: str) -> str:
    """Hashes lock, checkpoint, and invocation summary deterministically into 16 hex chars."""
    if sm is None:
        return hashlib.sha256(f"none:{conv_id}".encode("utf-8")).hexdigest()[:16]
    try:
        conn = sm.get_connection()
        try:
            lock_row = conn.execute(
                "SELECT role, status, metadata_json FROM subagent_locks WHERE conversation_id = ?;", (conv_id,)
            ).fetchone()
            lock_summary: Dict[str, Any] = {}
            if lock_row:
                meta: Dict[str, Any] = {}
                try:
                    meta = json.loads(lock_row["metadata_json"] or "{}")
                except (json.JSONDecodeError, TypeError) as parse_err:
                    sys.stderr.write(f"[epic4_lifecycle_bridge] Lock metadata parse notice: {parse_err}\n")
                lock_summary = {
                    "role": lock_row["role"],
                    "status": lock_row["status"],
                    "active_count": meta.get("active_count", 0),
                    "roles": meta.get("roles", []),
                }
            cp_row = conn.execute(
                "SELECT COUNT(*) AS cnt, COALESCE(MAX(step_index), -1) AS max_step FROM checkpoints WHERE session_id = ?;",
                (conv_id,),
            ).fetchone()
            inv_row = conn.execute(
                "SELECT COUNT(*) AS cnt FROM tool_invocations WHERE session_id = ? AND tool_name != 'invoke_subagent';",
                (conv_id,),
            ).fetchone()
            summary = {
                "conv_id": conv_id,
                "lock": lock_summary,
                "checkpoints": [int(cp_row["cnt"]), int(cp_row["max_step"])] if cp_row else [0, -1],
                "invocations": int(inv_row["cnt"]) if inv_row else 0,
            }
            return hashlib.sha256(json.dumps(summary, sort_keys=True, ensure_ascii=False).encode("utf-8")).hexdigest()[:16]
        finally:
            conn.close()
    except Exception as err:
        sys.stderr.write(f"[epic4_lifecycle_bridge] State digest fallback: {err}\n")
        return hashlib.sha256(f"fallback:{conv_id}".encode("utf-8")).hexdigest()[:16]


def _run_breaker(sm: Any, conv_id: str, prompt_text: str, tool_sig: str, fallback_reason: str) -> Tuple[bool, str]:
    """Evaluates progress via SemanticCircuitBreaker and formats denial without raw exceptions."""
    from semantic_circuit_breaker import SemanticCircuitBreaker

    eval_res = SemanticCircuitBreaker(db_path=resolve_telemetry_db_path()).evaluate_progress(
        conv_id, prompt_text, state_digest=compute_state_digest(sm, conv_id), tool_sig=tool_sig
    )
    if not eval_res.get("allowed", True):
        return False, f"🛡️ HARNESS CIRCUIT BREAKER: {eval_res.get('reason', fallback_reason)}"
    return True, ""


def evaluate_spawn_epic4(sm: Any, conv_id: str, caller_role: str, subagents: List[Any], entry: Dict[str, Any]) -> Tuple[bool, str]:
    """Frames spawn prompt for prefix cache and checks semantic circuit breaker."""
    try:
        from prefix_cache import PrefixCacheManager

        items = subagents if isinstance(subagents, list) else []
        target_roles = [str(s.get("TypeName") or s.get("typeName") or "subagent") for s in items if isinstance(s, dict)] or ["subagent"]
        prompts = [str(s.get("Prompt") or s.get("prompt") or "") for s in items if isinstance(s, dict)]
        unique_roles = sorted(set(target_roles))
        static_sections = {
            "caller_role": caller_role or "orchestrar",
            "target_roles": unique_roles,
            "schemas": {r: LEAF_SCHEMAS.get(r) or L1_SCHEMAS.get(r) or [] for r in unique_roles},
            "workspace_rules": "8-Inviolable-Laws-Law1-Law7",
        }
        dynamic_sections = {"conv_id": conv_id, "prompts": prompts, "active_targets": target_roles}
        cache_res = PrefixCacheManager(db_path=resolve_telemetry_db_path()).frame_and_evaluate(
            conv_id, target_roles[0], static_sections, dynamic_sections
        )
        if isinstance(entry, dict):
            entry["prefix_hash"] = cache_res["prefix_hash"]
            entry["cache_hit"] = cache_res["cache_hit"]
        prompt_text = "\n".join(p for p in prompts if p.strip()).strip()
        if not prompt_text:
            return True, ""
        prompt_hash = hashlib.sha256(prompt_text.encode("utf-8")).hexdigest()[:12]
        return _run_breaker(sm, conv_id, prompt_text, f"spawn:{target_roles[0]}:{prompt_hash}", "Loop detected")
    except Exception as err:
        sys.stderr.write(f"[epic4_lifecycle_bridge] Spawn eval notice: {err}\n")
        return True, ""


def evaluate_tool_epic4(sm: Any, conv_id: str, tool_name: str, args: Dict[str, Any]) -> Tuple[bool, str]:
    """Evaluates pre-tool call against SemanticCircuitBreaker."""
    if not tool_name or tool_name == "manage_task":
        return True, ""
    try:
        args_json = json.dumps(args or {}, sort_keys=True, ensure_ascii=False)
        args_hash = hashlib.sha256(args_json.encode("utf-8")).hexdigest()[:12]
        return _run_breaker(sm, conv_id, f"{tool_name} {args_json}", f"{tool_name}:{args_hash}", "Redundant tool call loop")
    except Exception as err:
        sys.stderr.write(f"[epic4_lifecycle_bridge] Tool eval notice: {err}\n")
        return True, ""


def evaluate_finish_epic4(sm: Any, conv_id: str, subagent_role: Optional[str], message_content: str) -> Tuple[bool, str]:
    """Evaluates subagent finish payload against semantic non-convergence breaker."""
    msg_text = str(message_content or "")
    if not msg_text.strip():
        return True, ""
    try:
        msg_hash = hashlib.sha256(msg_text.encode("utf-8")).hexdigest()[:12]
        return _run_breaker(sm, conv_id, msg_text, f"finish:{subagent_role or 'subagent'}:{msg_hash}", "Semantic non-convergence")
    except Exception as err:
        sys.stderr.write(f"[epic4_lifecycle_bridge] Finish eval notice: {err}\n")
        return True, ""


def evaluate_grill_me_spawn(payload: Dict[str, Any], subagents: List[Any]) -> Tuple[bool, str]:
    """Evaluates Grill-Me ambiguity gate for code-engineer and product-lead spawns."""
    try:
        gated_roles = {"code-engineer", "product-lead"}
        items = subagents if isinstance(subagents, list) else []
        roles = {str(s.get("TypeName") or s.get("typeName") or "") for s in items if isinstance(s, dict)}
        tc = payload.get("toolCall") or payload.get("tool_call") or {}
        args = (tc.get("args") if isinstance(tc, dict) else None) or payload.get("args") or {}
        if isinstance(args, dict):
            top_role = args.get("TypeName") or args.get("typeName")
            if top_role:
                roles.add(str(top_role))
        if not (roles & gated_roles):
            return True, ""
        import grill_me_gate

        res = grill_me_gate.check_grill_me_gate(payload)
        if res.get("decision") == "deny":
            return False, str(res.get("reason") or "Blocked by Grill-Me gate")
        return True, ""
    except Exception as err:
        sys.stderr.write(f"[epic4_lifecycle_bridge] Grill-Me spawn eval notice: {err}\n")
        return True, ""
