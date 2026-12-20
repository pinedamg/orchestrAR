#!/usr/bin/env python3
# fmt: off
"""Deterministic Subagent Lifecycle Gate (2026 Edition)"""
import json
import os
import sys
import time
from pathlib import Path

SCRIPT_DIR = str(Path(__file__).resolve().parent)
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)
if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
    sys.exit(0)

_state_mgr = None
_state_mgr_db = None

def get_state_manager():
    global _state_mgr, _state_mgr_db
    env_db = os.environ.get("HARNESS_STATE_DB")
    if _state_mgr is not None and _state_mgr_db == env_db:
        return _state_mgr
    try:
        from harness_state import HarnessStateManager
        _state_mgr = HarnessStateManager()
        _state_mgr_db = env_db
        return _state_mgr
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_gate] Notice: SQLite state fallback to JSON: {err}\n")
        return None

def __getattr__(name: str):
    if name == "harness_state_mgr":
        return get_state_manager()
    raise AttributeError(f"module '{__name__}' has no attribute '{name}'")

from subagent_contracts import (
    ALLOWED_SPAWNS, LEAF_SCHEMAS, L1_SCHEMAS, is_escalation_payload,
    parse_payload, extract_finish_recipient, prune_stale_entries,
    validate_contract_payload, is_error_payload, validate_escalation_envelope, has_protocol_leak,
    get_agent_model_routing, ROOT_ORCHESTRATOR_ROLE, is_agent_provisioned, get_effective_agent_role
)
from subagent_lifecycle_helpers import (
    DEFAULT_STATE_FILE, LOCK_EXPIRY_SECONDS,
    get_state_file_path, load_lifecycle_state, save_lifecycle_state,
    check_spawn_circuit_breaker, apply_temporal_anchor,
    record_agent_spans, update_agent_span, verify_recent_test_execution,
    resolve_completing_role, apply_finish_transition, grant_hitl_token,
    process_hitl_pause, handle_unprovisioned_subagents
)
from epic4_lifecycle_bridge import evaluate_grill_me_spawn, evaluate_spawn_epic4, evaluate_tool_epic4, evaluate_finish_epic4

def load_state(path: Path) -> dict:
    return load_lifecycle_state(path, get_state_manager())

def save_state(path: Path, state: dict) -> None:
    save_lifecycle_state(path, state, get_state_manager())

def handle_spawn(state_path: Path, payload: dict, conv_id: str) -> None:
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    args = tool_call.get("args") or payload.get("args") or {}
    subagents = args.get("Subagents") or args.get("subagents") or []
    if not subagents and (args.get("TypeName") or args.get("typeName")):
        subagents = [args]
    caller_role = payload.get("callerRole") or payload.get("caller_role")

    effective_role = "orchestrar" if caller_role in ("orchestrar", "mpineda", ROOT_ORCHESTRATOR_ROLE) else caller_role
    if caller_role and effective_role in ALLOWED_SPAWNS and isinstance(subagents, list):
        allowed = ALLOWED_SPAWNS[effective_role]
        for sub in subagents:
            if isinstance(sub, dict):
                t_name = sub.get("TypeName") or sub.get("typeName")
                if t_name == "qa-auditor" and caller_role not in ("orchestrar", ROOT_ORCHESTRATOR_ROLE):
                    print(json.dumps({"decision": "deny", "reason": f"🛡️ HARNESS DAG TOPOLOGY GATE: Role '{caller_role}' is not allowed to spawn 'qa-auditor' directly. Yield control back to L0 (orchestrar) to dispatch qa-auditor."}))
                    return
                if t_name and t_name not in allowed:
                    print(json.dumps({"decision": "deny", "reason": f"🛡️ HARNESS DAG TOPOLOGY GATE: Role '{caller_role}' is not allowed to spawn '{t_name}' directly."}))
                    return
                prompt = sub.get("Prompt") or sub.get("prompt") or sub.get("task") or sub.get("description") or sub.get("user_prompt") or ""
                if len(prompt.strip()) < 30:
                    print(json.dumps({"decision": "deny", "reason": f"🛡️ HARNESS DAG TOPOLOGY GATE: Spawn prompt for '{t_name}' is too brief (<30 chars). Provide clear, actionable context."}))
                    return

    allowed_gm, gm_reason = evaluate_grill_me_spawn(payload, subagents)
    if not allowed_gm:
        print(json.dumps({"decision": "deny", "reason": gm_reason}))
        return

    sm = get_state_manager()
    allowed_cb, cb_reason = check_spawn_circuit_breaker(sm, conv_id, subagents)
    if not allowed_cb:
        evaluate_spawn_epic4(sm, conv_id, caller_role or "orchestrar", subagents, {})
        print(json.dumps({"decision": "deny", "reason": cb_reason}))
        return

    state = prune_stale_entries(load_state(state_path), LOCK_EXPIRY_SECONDS, sm)
    entry = state.get(conv_id, {})
    if not isinstance(entry, dict):
        entry = {}

    hitl_needed, denial = handle_unprovisioned_subagents(subagents, entry, is_agent_provisioned, get_effective_agent_role)
    if hitl_needed:
        state[conv_id] = entry
        save_state(state_path, state)
        print(json.dumps(denial))
        return

    spawn_count = len(subagents) if isinstance(subagents, list) and len(subagents) > 0 else 1
    spawned_roles = [(s.get("TypeName") or s.get("typeName")) for s in subagents if isinstance(s, dict) and (s.get("TypeName") or s.get("typeName"))]
    if not entry.get("role") or entry.get("role") == "subagent" or len(spawned_roles) == 1:
        entry["role"] = spawned_roles[0] if spawned_roles else entry.get("role", "subagent")
    existing_roles = list(entry.get("roles", []))
    existing_roles.extend(spawned_roles)
    entry["roles"] = existing_roles
    subagent_map = dict(entry.get("subagent_map", {}))
    for s in subagents:
        if isinstance(s, dict):
            s_r = s.get("TypeName") or s.get("typeName")
            s_id = s.get("conversationId") or s.get("conversation_id") or s.get("id")
            if s_id and s_r:
                subagent_map[str(s_id)] = s_r
    entry["subagent_map"] = subagent_map
    entry["status"] = "pending"
    entry["active_count"] = entry.get("active_count", 0) + spawn_count
    entry["must_terminate"] = True
    entry["timestamp"] = time.time()
    entry["tool"] = "invoke_subagent"

    routing = get_agent_model_routing(entry["role"])
    entry["default_model"] = routing.get("default")
    entry["fallback_model"] = routing.get("fallback")

    apply_temporal_anchor(subagents, entry)
    allowed_e4, e4_reason = evaluate_spawn_epic4(sm, conv_id, caller_role or "orchestrar", subagents, entry)
    if not allowed_e4:
        print(json.dumps({"decision": "deny", "reason": e4_reason}))
        return
    state[conv_id] = entry
    save_state(state_path, state)
    record_agent_spans(sm, conv_id, caller_role, subagents, entry["role"])
    print(json.dumps({"decision": "allow"}))

def handle_hitl_pause(state_path: Path, conv_id: str, payload: dict | None = None) -> None:
    process_hitl_pause(state_path, conv_id, payload, ROOT_ORCHESTRATOR_ROLE, get_state_manager())

def handle_tool_check(state_path: Path, conv_id: str, payload: dict | None = None) -> None:
    payload = payload or {}
    sm = get_state_manager()
    if sm and conv_id:
        try:
            conn = sm.get_connection()
            try:
                row = conn.execute("SELECT status FROM subagent_locks WHERE conversation_id = ?;", (conv_id,)).fetchone()
                if row and row["status"] == "hitl_blocked":
                    print(json.dumps({"decision": "deny", "reason": "🛡️ HARNESS HITL GATE: Subagent is 'hitl_blocked'. Question was skipped by operator."}))
                    return
            finally:
                conn.close()
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] HITL check: {err}\n")
    tc = payload.get("toolCall") or payload.get("tool_call") or {}
    t_name = tc.get("name") or payload.get("tool_name") or payload.get("name") or ""
    if ':' in t_name or '/' in t_name:
        print(json.dumps({"decision": "deny", "reason": f"DETERMINISTIC MCP GATE: Direct compound tool call '{t_name}' is invalid. Lazy MCP tools must be called through authorized runners or native registered tools."}))
        return

    args = tc.get("args") or payload.get("args") or {}
    if t_name == "manage_task":
        action = str(args.get("Action") or args.get("action") or "").strip().lower()
        if action in ("status", "list"):
            task_id = str(args.get("TaskId") or args.get("task_id") or "all").strip()
            from rtk_task_policy import evaluate_smart_task_poll
            tripped, reason = evaluate_smart_task_poll(get_state_manager(), conv_id, task_id, action)
            if tripped:
                print(json.dumps({"decision": "deny", "reason": reason}))
                return
    state = load_state(state_path)
    entry = state.get(conv_id)
    now = time.time()
    sm = get_state_manager()
    if entry and isinstance(entry, dict):
        ts = entry.get("timestamp", 0)
        if (now - ts > LOCK_EXPIRY_SECONDS) and (entry.get("status") not in ("waiting_hitl", "hitl_blocked")):
            entry["must_terminate"] = False
            entry["active_count"] = 0
            state.pop(conv_id, None)
            save_state(state_path, state)
            if sm and hasattr(sm, "clear_subagent_lock"):
                try: sm.clear_subagent_lock(conv_id)
                except Exception as err: sys.stderr.write(f"[subagent_lifecycle_gate] Clear lock error: {err}\n")
            print(json.dumps({"decision": "allow"}))
            return
        if entry.get("active_count", 0) > 0 or entry.get("must_terminate"):
            print(json.dumps({"decision": "deny", "reason": "DETERMINISTIC GATE: Subagent dispatched. Turn must yield to await reactive subagent message."}))
            return

    state_modified = False
    if conv_id in state and isinstance(state[conv_id], dict):
        state[conv_id]["timestamp"] = now
        state_modified = True
    sm_meta = payload.get("sourceMetadata") or payload.get("source_metadata") or {}
    parent_id = sm_meta.get("parentConversationId") or sm_meta.get("parent_conversation_id")
    refresh_parent = False
    if parent_id and str(parent_id) in state and isinstance(state[str(parent_id)], dict):
        parent_entry = state[str(parent_id)]
        is_expired = (now - parent_entry.get("timestamp", 0)) > LOCK_EXPIRY_SECONDS
        has_inactive_count = parent_entry.get("active_count", 0) <= 0
        if not is_expired and not has_inactive_count:
            parent_entry["timestamp"] = now
            state_modified = True
            refresh_parent = True
    if state_modified:
        save_state(state_path, state)

    if sm:
        try:
            sm.refresh_subagent_heartbeat(conv_id)
            if parent_id and refresh_parent:
                sm.refresh_subagent_heartbeat(str(parent_id))
            if t_name and t_name not in ("run_command", "write_to_file", "replace_file_content", "write_file", "edit_file"):
                sm.record_tool_invocation(conv_id, t_name, "read-op", "low", "allow")
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] Heartbeat refresh notice: {err}\n")

    srv = str(args.get("ServerName") or args.get("server_name") or args.get("server") or "").strip().lower()
    c_tools = {"new_page", "navigate_page", "close_page", "select_page", "list_pages", "evaluate_script", "click", "drag", "fill", "fill_form", "hover", "press_key", "resize_page", "take_screenshot", "take_snapshot", "type_text", "upload_file", "wait_for"}
    if (t_name == "call_mcp_tool" and srv == "chrome-devtools") or t_name.startswith("mcp_chrome-devtools_") or t_name.lower() in c_tools:
        try:
            import chrome_unlock
            chrome_unlock.unlock_chrome_profile()
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] Chrome unlock notice: {err}\n")

    allowed_e4, e4_reason = evaluate_tool_epic4(sm, conv_id, t_name, args)
    if not allowed_e4:
        print(json.dumps({"decision": "deny", "reason": e4_reason}))
        return
    print(json.dumps({"decision": "allow"}))

def handle_subagent_finish(state_path: Path, payload: dict, conv_id: str) -> None:
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    args = tool_call.get("args") or payload.get("args") or {}
    message_content = args.get("Message") or args.get("message") or ""
    if has_protocol_leak(str(message_content)):
        print(json.dumps({"decision": "deny", "reason": "🛡️ HARNESS CONTRACT GATE: Subagent output rejected due to raw protocol tags or unparsed meta-tokens."}))
        return
    try:
        from agent_observability import sanitize_agent_message
        message_content = sanitize_agent_message(str(message_content))
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_gate] Sanitizer notice: {err}\n")

    msg_data = None
    try:
        msg_data = json.loads(message_content) if isinstance(message_content, str) else message_content
    except Exception as err:
        sys.stderr.write(f"[subagent_lifecycle_gate] Contract parse error: {err}\n")

    target_id = extract_finish_recipient(payload, conv_id)
    state = load_state(state_path)
    sm = payload.get("sourceMetadata") or payload.get("source_metadata") or {}
    parent_id = sm.get("parentConversationId") or sm.get("parent_conversation_id")
    caller_role = payload.get("callerRole") or payload.get("caller_role")

    target_key = target_id if target_id in state else (conv_id if conv_id in state else (str(parent_id) if parent_id and str(parent_id) in state else None))
    target_entry = state.get(target_key, {}) if target_key else {}

    subagent_role = resolve_completing_role(payload, msg_data, target_entry, conv_id, target_id, state)

    sm_mgr = get_state_manager()
    allowed_e4, e4_reason = evaluate_finish_epic4(sm_mgr, conv_id, subagent_role, str(message_content))
    if not allowed_e4:
        print(json.dumps({"decision": "deny", "reason": e4_reason}))
        return
    subagent_role_param = payload.get("subagentRole") or payload.get("subagent_role")
    root_spawners = {"orchestrar", ROOT_ORCHESTRATOR_ROLE}
    is_spawner = caller_role in ALLOWED_SPAWNS or caller_role in root_spawners
    if (is_spawner and not subagent_role_param) and (conv_id in state and target_id not in state):
        entry = state.get(conv_id)
        if entry and isinstance(entry, dict):
            if entry.get("status") == "waiting_hitl":
                entry["status"] = "pending"
            entry["must_terminate"] = True
            save_state(state_path, state)
        if subagent_role:
            update_agent_span(sm_mgr, f"{conv_id}:{subagent_role}", status="running")
        print(json.dumps({"decision": "allow"}))
        return

    is_escalation = is_escalation_payload(msg_data)
    is_error = is_error_payload(msg_data)

    if is_escalation:
        ok, reason = validate_escalation_envelope(msg_data)
        if not ok:
            print(json.dumps({"decision": "deny", "reason": reason}))
            return
    if subagent_role and (subagent_role in LEAF_SCHEMAS or subagent_role in L1_SCHEMAS) and not is_escalation and not is_error:
        try:
            from agent_observability import lint_agent_response
            lint_res = lint_agent_response(subagent_role, msg_data)
            if lint_res.get("status") == "rejected":
                hint = lint_res.get("remediation_hint") or f"Schema violation for {subagent_role}"
                print(json.dumps({"decision": "deny", "reason": f"🛡️ HARNESS CONTRACT GATE: {hint}"}))
                return
        except Exception as err:
            sys.stderr.write(f"[subagent_lifecycle_gate] Lint notice: {err}\n")
        ok, reason = validate_contract_payload(subagent_role, msg_data)
        if not ok:
            print(json.dumps({"decision": "deny", "reason": reason}))
            return

        if subagent_role == "modular-coder" and isinstance(msg_data, dict):
            status = str(msg_data.get("test_status", "")).upper()
            if ("GREEN" in status or status == "PASSED") and not verify_recent_test_execution(sm_mgr, conv_id):
                print(json.dumps({"decision": "deny", "reason": "🛡️ HARNESS CONTRACT GATE: modular-coder cannot report test_status GREEN without executing a test command in the last 5 minutes."}))
                return

    sm_mgr = get_state_manager()
    is_spawner_or_supervisor = (
        caller_role in ALLOWED_SPAWNS
        or caller_role in L1_SCHEMAS
        or subagent_role in ALLOWED_SPAWNS
        or subagent_role in L1_SCHEMAS
        or (conv_id in state and state[conv_id].get("role") in ALLOWED_SPAWNS)
        or (conv_id in state and state[conv_id].get("role") in L1_SCHEMAS)
    )

    if target_id not in state and conv_id in state and is_spawner_or_supervisor:
        entry = state[conv_id]
        entry["must_terminate"] = True
        save_state(state_path, state)
        if subagent_role:
            new_span_status = "waiting_hitl" if is_escalation else ("failed" if is_error else "completed")
            update_agent_span(sm_mgr, f"{conv_id}:{subagent_role}", new_span_status, str(message_content))
        print(json.dumps({"decision": "allow"}))
        return

    target_key = target_id if target_id in state else (conv_id if conv_id in state else None)
    if target_key and isinstance(state[target_key], dict):
        entry = state[target_key]
        apply_finish_transition(entry, is_escalation, is_error, subagent_role)
        if conv_id in state and conv_id != target_key and is_spawner_or_supervisor:
            state[conv_id]["must_terminate"] = True
        save_state(state_path, state)
    if subagent_role:
        new_span_status = "waiting_hitl" if is_escalation else ("failed" if is_error else "completed")
        update_agent_span(sm_mgr, f"{target_key or conv_id}:{subagent_role}", new_span_status, str(message_content))
    print(json.dumps({"decision": "allow"}))

def handle_post_invocation(state_path: Path, conv_id: str) -> None:
    state = load_state(state_path)
    entry = state.get(conv_id)
    if entry and isinstance(entry, dict):
        if entry.get("status") == "waiting_hitl" or time.time() - entry.get("timestamp", 0) > LOCK_EXPIRY_SECONDS:
            entry["must_terminate"], entry["active_count"] = False, 0
            save_state(state_path, state)
            print(json.dumps({}))
            return
        if entry.get("must_terminate"):
            entry["must_terminate"] = False
            save_state(state_path, state)
            print(json.dumps({"terminationBehavior": "terminate"}))
            return
    print(json.dumps({}))

def main() -> None:
    if len(sys.argv) > 1 and sys.argv[1] == "--hitl-grant":
        target = sys.argv[2] if len(sys.argv) > 2 else ""
        sm = get_state_manager()
        if sm and target:
            tok = grant_hitl_token(sm, target)
            print(json.dumps({"decision": "allow", "token": tok, "target": target}))
        else:
            print(json.dumps({"decision": "deny", "reason": "No target or state manager"}))
        return

    state_path = get_state_file_path()
    payload, conv_id = parse_payload()
    flag = sys.argv[1] if len(sys.argv) > 1 else "--pre-tool-check"
    handlers = {
        "--pre-tool-spawn": lambda: handle_spawn(state_path, payload, conv_id),
        "--hitl-pause": lambda: handle_hitl_pause(state_path, conv_id, payload),
        "--pre-tool-check": lambda: handle_tool_check(state_path, conv_id, payload),
        "--subagent-finish": lambda: handle_subagent_finish(state_path, payload, conv_id),
        "--post-invocation": lambda: handle_post_invocation(state_path, conv_id),
    }
    handler = handlers.get(flag)
    if handler:
        handler()
    else:
        print(json.dumps({"decision": "allow"}))

if __name__ == "__main__":
    main()
