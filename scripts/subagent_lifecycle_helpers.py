#!/usr/bin/env python3
"""Helper utilities for subagent lifecycle management, spans, and circuit breaker."""
import hashlib
import json
import os
import sys
import time
from datetime import datetime
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

DEFAULT_STATE_FILE = Path.home() / ".agents/run/pending_subagents.json"
LOCK_EXPIRY_SECONDS = 120.0

def get_state_file_path() -> Path:
    env_path = os.environ.get("SUBAGENT_STATE_FILE")
    return Path(env_path) if env_path else DEFAULT_STATE_FILE

def load_lifecycle_state(path: Path, harness_state_mgr: Any) -> dict:
    if os.environ.get("SUBAGENT_STATE_FILE"):
        try:
            return json.loads(path.read_text(encoding="utf-8")) if path.exists() and path.stat().st_size > 0 else {}
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] Failed to load state from test file: {err}\n")
            return {}
    if harness_state_mgr:
        try:
            locks = harness_state_mgr.get_active_locks()
            return {cid: {
                "role": info.get("role") or info.get("metadata", {}).get("role", "subagent"),
                "roles": info.get("metadata", {}).get("roles", [info.get("role", "subagent")]),
                "status": info.get("status") or info.get("metadata", {}).get("status", "pending"),
                "active_count": info.get("metadata", {}).get("active_count", 1),
                "must_terminate": info.get("metadata", {}).get("must_terminate", False),
                "timestamp": info.get("timestamp", time.time()),
                "tool": info.get("metadata", {}).get("tool", "invoke_subagent"),
                "default_model": info.get("metadata", {}).get("default_model"),
                "fallback_model": info.get("metadata", {}).get("fallback_model"),
            } for cid, info in locks.items()}
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] SQLite load fallback: {err}\n")
    if path.exists():
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
            now = time.time()
            return {cid: e for cid, e in data.items() if isinstance(e, dict) and now - e.get("timestamp", 0) <= LOCK_EXPIRY_SECONDS}
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] Failed to load state from file: {err}\n")
    return {}

def save_lifecycle_state(path: Path, state: dict, harness_state_mgr: Any) -> None:
    if harness_state_mgr and not os.environ.get("SUBAGENT_STATE_FILE"):
        try:
            for conv_id, entry in state.items():
                if isinstance(entry, dict):
                    if entry.get("active_count", 0) <= 0 and not entry.get("must_terminate"):
                        harness_state_mgr.clear_subagent_lock(conv_id)
                    else:
                        harness_state_mgr.set_subagent_lock(
                            conversation_id=conv_id,
                            role=entry.get("role", "subagent"),
                            ttl_seconds=LOCK_EXPIRY_SECONDS,
                            metadata=entry
                        )
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] SQLite save fallback: {err}\n")
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        import uuid
        temp_file = path.with_name(f"{path.name}.tmp.{os.getpid()}.{uuid.uuid4().hex[:8]}")
        temp_file.write_text(json.dumps(state, indent=2), encoding="utf-8")
        temp_file.replace(path)
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_gate] Failed to save state: {err}\n")

def check_spawn_circuit_breaker(harness_state_mgr: Any, conv_id: str, subagents: List[Dict[str, Any]]) -> Tuple[bool, str]:
    """Evaluates spawn frequency without marking invocations as failures. Trips if >= 3 in 300s."""
    if os.environ.get("SUBAGENT_STATE_FILE") and not os.environ.get("HARNESS_STATE_DB"):
        return True, ""
    for sub in (subagents if isinstance(subagents, list) and subagents else []):
        if isinstance(sub, dict):
            t_name = sub.get("TypeName") or sub.get("typeName") or "subagent"
            prompt = str(sub.get("Prompt") or sub.get("prompt") or "")
            spawn_sig = hashlib.sha256(f"{t_name}:{prompt.strip()}".encode("utf-8")).hexdigest()[:16]
            if harness_state_mgr:
                try:
                    count = harness_state_mgr.get_recent_repeated_invocations(conv_id, "invoke_subagent", spawn_sig, window_seconds=300.0)
                    if count >= 2:
                        reason = f"🛡️ HARNESS CIRCUIT BREAKER: Subagent '{t_name}' spawned >= 3 times with identical prompt in 300s. Task execution halted to prevent infinite loop."
                        try:
                            from telemetry_manager import emit_telemetry
                            emit_telemetry("circuit_breaker_trip", {"session_id": conv_id, "signature": spawn_sig}, status="tripped")
                        except Exception as telem_err:
                            sys.stderr.write(f"[subagent_lifecycle_helpers] Telemetry notice: {telem_err}\n")
                        return False, reason
                    harness_state_mgr.record_tool_invocation(conv_id, "invoke_subagent", spawn_sig, "subagent", "allow")
                except Exception as err:
                    sys.stderr.write(f"[subagent_lifecycle_gate] Circuit breaker error: {err}\n")
    return True, ""

def apply_temporal_anchor(subagents: List[Dict[str, Any]], entry: Dict[str, Any]) -> None:
    """Injects temporal anchor tags into tech-researcher prompts if absent."""
    c_date, c_year = datetime.now().strftime("%Y-%m-%d"), datetime.now().year
    anchor_tag = f"[TEMPORAL ANCHOR: Current Date is {c_date}. Target Window: {c_year}/{c_year + 1}. Years < {c_year} are obsolete.]"
    for sub in (subagents if isinstance(subagents, list) and subagents else []):
        if isinstance(sub, dict) and (sub.get("TypeName") or sub.get("typeName")) == "tech-researcher":
            p_val = sub.get("Prompt") or sub.get("prompt") or ""
            if "[TEMPORAL ANCHOR:" not in p_val:
                anchored = f"{anchor_tag} {p_val}".strip()
                if "Prompt" in sub:
                    sub["Prompt"] = anchored
                else:
                    sub["prompt"] = anchored
            entry["prompt"] = sub.get("Prompt") or sub.get("prompt") or ""

def record_agent_spans(harness_state_mgr: Any, conv_id: str, caller_role: Optional[str], subagents: List[Dict[str, Any]], default_role: str) -> None:
    """Records running agent spans in SQLite harness state for live tracking."""
    if not harness_state_mgr or not hasattr(harness_state_mgr, "record_agent_span"):
        return
    try:
        from subagent_contracts import get_agent_model_routing, ROOT_ORCHESTRATOR_ROLE
    except Exception as import_err:
        sys.stderr.write(f"[subagent_lifecycle_helpers] Import routing notice: {import_err}\n")
        get_agent_model_routing = None
    try:
        targets = subagents if isinstance(subagents, list) and subagents else [{"TypeName": default_role}]
        for sub in targets:
            if isinstance(sub, dict):
                r_name = sub.get("TypeName") or sub.get("typeName") or default_role
                p_txt = str(sub.get("Prompt") or sub.get("prompt") or "")[:300]
                routing = get_agent_model_routing(r_name) if get_agent_model_routing else {"default": "inherit", "fallback": None}
                harness_state_mgr.record_agent_span(
                    span_id=f"{conv_id}:{r_name}",
                    session_id=conv_id,
                    parent_role=str(caller_role or (ROOT_ORCHESTRATOR_ROLE if "ROOT_ORCHESTRATOR_ROLE" in dir() and ROOT_ORCHESTRATOR_ROLE else "orchestrar")),
                    agent_role=str(r_name),
                    status="running",
                    prompt_preview=p_txt,
                    est_tokens=max(1, len(p_txt) // 4),
                )
                try:
                    from telemetry_manager import emit_telemetry
                    emit_telemetry("subagent_span_recorded", {
                        "span_id": f"{conv_id}:{r_name}",
                        "session_id": conv_id,
                        "caller_role": caller_role or (ROOT_ORCHESTRATOR_ROLE if "ROOT_ORCHESTRATOR_ROLE" in dir() and ROOT_ORCHESTRATOR_ROLE else "orchestrar"),
                        "agent_role": str(r_name),
                        "default_model": routing.get("default"),
                        "fallback_model": routing.get("fallback"),
                    }, status="running")
                except Exception as telem_err:
                    sys.stderr.write(f"[subagent_lifecycle_helpers] Span telemetry notice: {telem_err}\n")
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_gate] Span record notice: {err}\n")

def update_agent_span(harness_state_mgr: Any, span_id: str, status: str, preview: str = "") -> None:
    """Updates an existing agent span status and optional preview."""
    if not harness_state_mgr or not hasattr(harness_state_mgr, "update_agent_span"):
        return
    try:
        kwargs: Dict[str, Any] = {"status": status}
        if preview:
            trimmed = preview[:300]
            kwargs["response_preview"] = trimmed
            kwargs["est_tokens"] = max(1, len(trimmed) // 4)
        harness_state_mgr.update_agent_span(span_id, **kwargs)
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_gate] Span update notice: {err}\n")

def verify_recent_test_execution(harness_state_mgr: Any, conv_id: str, window_seconds: float = 300.0) -> bool:
    """Checks if a test execution occurred within window for modular-coder GREEN confirmation."""
    if not harness_state_mgr:
        return True
    try:
        conn = harness_state_mgr.get_connection()
        try:
            row = conn.execute(
                "SELECT COUNT(*) FROM tool_invocations WHERE session_id = ? AND tool_name = 'run_command' AND risk_tier = 'test' AND decision = 'allow' AND created_at >= ?;",
                (conv_id, time.time() - window_seconds),
            ).fetchone()
            return bool(row and row[0] > 0)
        finally:
            conn.close()
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_gate] Test verification notice: {err}\n")
        return True

def can_spawn(caller_role: str, target_role: str) -> bool:
    """Check if caller_role is permitted to spawn target_role."""
    try:
        from subagent_contracts import ALLOWED_SPAWNS, ROOT_ORCHESTRATOR_ROLE
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_helpers] Import notice: {err}\n")
        ALLOWED_SPAWNS = {}
        ROOT_ORCHESTRATOR_ROLE = "orchestrar"
    if caller_role in ("orchestrar", "mpineda", ROOT_ORCHESTRATOR_ROLE):
        allowed = ALLOWED_SPAWNS.get("orchestrar", set())
        if ROOT_ORCHESTRATOR_ROLE in ALLOWED_SPAWNS:
            allowed |= ALLOWED_SPAWNS[ROOT_ORCHESTRATOR_ROLE]
        return target_role in allowed
    return target_role in ALLOWED_SPAWNS.get(caller_role, set())

def resolve_completing_role(
    payload: Dict[str, Any],
    msg_data: Any,
    target_entry: Dict[str, Any],
    conv_id: str,
    target_id: str,
    state: Dict[str, Any],
) -> Optional[str]:
    """Deterministically identifies the completing subagent role in parallel execution."""
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    args = tool_call.get("args") or payload.get("args") or {}
    sm_meta = payload.get("sourceMetadata") or payload.get("source_metadata") or {}

    role = (
        payload.get("subagentRole") or payload.get("subagent_role") or payload.get("role")
        or payload.get("TypeName") or payload.get("typeName")
        or sm_meta.get("subagentRole") or sm_meta.get("subagent_role") or sm_meta.get("role")
        or sm_meta.get("TypeName") or sm_meta.get("typeName")
        or args.get("role") or args.get("subagent_role") or args.get("TypeName")
    )
    if role:
        return str(role)

    if isinstance(msg_data, dict):
        role = (
            msg_data.get("role") or msg_data.get("subagent_role")
            or msg_data.get("TypeName") or msg_data.get("typeName")
        )
        if not role and isinstance(msg_data.get("data"), dict):
            role = (
                msg_data["data"].get("role") or msg_data["data"].get("subagent_role")
                or msg_data["data"].get("TypeName")
            )
        if role:
            return str(role)

    if isinstance(target_entry, dict):
        subagent_map = target_entry.get("subagent_map", {})
        if conv_id in subagent_map:
            return subagent_map[conv_id]
    if conv_id in state and isinstance(state[conv_id], dict) and state[conv_id].get("role"):
        return state[conv_id]["role"]

    active_roles = list(target_entry.get("roles", [])) if isinstance(target_entry, dict) else []
    if active_roles:
        if len(active_roles) == 1:
            return active_roles[0]
        if isinstance(msg_data, dict):
            try:
                from subagent_contracts import validate_contract_payload, LEAF_SCHEMAS, L1_SCHEMAS
                matched = [r for r in active_roles if validate_contract_payload(r, msg_data)[0]]
                if matched:
                    return matched[0]
                best_r, best_c = None, 0
                keys = set(msg_data.keys())
                if isinstance(msg_data.get("data"), dict):
                    keys |= set(msg_data["data"].keys())
                for r in active_roles:
                    schema_keys = set(LEAF_SCHEMAS.get(r, []) or L1_SCHEMAS.get(r, []))
                    overlap = len(keys & schema_keys)
                    if overlap > best_c:
                        best_c = overlap
                        best_r = r
                if best_r:
                    return best_r
            except Exception as err:
                sys.stderr.write(f"[subagent_lifecycle_helpers] Schema match notice: {err}\n")
        return active_roles[0]

    return state.get(target_id, {}).get("role") or state.get(conv_id, {}).get("role")


def apply_finish_transition(entry: dict, is_escalation: bool, is_error: bool, subagent_role) -> None:
    if is_escalation:
        entry["status"], entry["must_terminate"] = "waiting_hitl", False
    elif is_error:
        entry["active_count"], entry["must_terminate"] = 0, False
    else:
        new_count = max(0, entry.get("active_count", 1) - 1)
        entry["active_count"] = new_count
        if new_count <= 0:
            entry["must_terminate"] = False
    roles_list = list(entry.get("roles", []))
    if not is_escalation and subagent_role and subagent_role in roles_list:
        roles_list.remove(subagent_role)
        entry["roles"] = roles_list
        if roles_list:
            entry["role"] = roles_list[0]
        else:
            entry.pop("role", None)


def grant_hitl_token(sm, target: str):
    is_hex = len(target) == 16 and all(c in "0123456789abcdefABCDEF" for c in target)
    if is_hex:
        return sm.grant_hitl_approval(target, approved_by="hitl_grant")
    return sm.grant_hitl_approval_by_session(target, approved_by="hitl_grant")

def process_hitl_pause(state_path: Path, conv_id: str, payload: dict | None, root_orchestrator_role: str, state_mgr) -> None:
    payload = payload or {}
    sm = payload.get("sourceMetadata") or payload.get("source_metadata") or {}
    parent_id = sm.get("parentConversationId") or sm.get("parent_conversation_id")
    caller_role = payload.get("callerRole") or payload.get("caller_role")
    if parent_id or (caller_role and caller_role not in {"orchestrar", root_orchestrator_role}):
        target_parent = parent_id or "parent"
        print(json.dumps({
            "decision": "deny",
            "reason": (
                f"🛡️ HARNESS SUBAGENT HITL GATE: Subagent '{caller_role or 'worker'}' cannot invoke 'ask_question' directly "
                f"(background subagents lack user TUI). Deliver question and options to parent agent ({target_parent}) "
                f"via send_message with 'status': 'escalation_required'. Parent agent will prompt user."
            )
        }))
        return
    state = load_lifecycle_state(state_path, state_mgr)
    if conv_id in state and isinstance(state[conv_id], dict):
        state[conv_id].update({"status": "waiting_hitl", "must_terminate": False, "active_count": 0})
        save_lifecycle_state(state_path, state, state_mgr)
    if state_mgr:
        try:
            state_mgr.update_lock_status(conv_id, "waiting_hitl")
            root_roles = {"orchestrar", "mpineda", root_orchestrator_role}
            if (not caller_role or caller_role in root_roles) and state_mgr:
                if not caller_role and hasattr(state_mgr, "approve_pending_hitl_commands"):
                    state_mgr.approve_pending_hitl_commands(conv_id, approved_by="ask_question")
                if hasattr(state_mgr, "grant_hitl_approval"):
                    state_mgr.grant_hitl_approval(f"session:{conv_id}", approved_by="ask_question")
            role_now = state.get(conv_id, {}).get("role", "subagent")
            update_agent_span(state_mgr, f"{conv_id}:{role_now}", status="waiting_hitl")
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] HITL pause notice: {err}\n")
    print(json.dumps({"decision": "allow"}))


def handle_unprovisioned_subagents(subagents: list, entry: dict, is_provisioned_fn, get_role_fn) -> tuple[bool, Optional[dict]]:
    """Inspect subagents for unprovisioned roles and apply fallback or HITL."""
    if not isinstance(subagents, list):
        return False, None
    for sub in subagents:
        if not isinstance(sub, dict):
            continue
        t_name = sub.get("TypeName") or sub.get("typeName")
        if t_name and not is_provisioned_fn(t_name):
            if os.environ.get("AGENT_FALLBACK_REQUIRE_HITL") == "1":
                entry.update({"status": "waiting_hitl", "must_terminate": False, "active_count": 0})
                return True, {"decision": "deny", "status": "waiting_hitl", "reason": f"Agent '{t_name}' unprovisioned, HITL required"}
            effective = get_role_fn(t_name)
            if "TypeName" in sub:
                sub["TypeName"] = effective
            if "typeName" in sub:
                sub["typeName"] = effective
            if "TypeName" not in sub and "typeName" not in sub:
                sub["TypeName"] = effective
            entry["fallback_applied"] = True
    return False, None
