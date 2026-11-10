#!/usr/bin/env python3
"""Tool Telemetry Gate - PostToolUse Hook and Execution Logger."""

import hashlib, json, os, sys, time, uuid
from pathlib import Path
from typing import Any, Dict, Optional

SCRIPT_DIR = str(Path(__file__).resolve().parent)
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

from telemetry_manager import HarnessTelemetryManager, emit_telemetry


def normalize_telemetry_payload(payload: dict) -> Dict[str, Any]:
    """Centralizes unmarshaling and field defaulting for tool execution payloads."""
    if not isinstance(payload, dict):
        payload = {}
    tc = payload.get("toolCall") or payload.get("tool_call") or {}
    tool_name = payload.get("tool_name") or tc.get("name") or payload.get("tool") or ""
    args = (
        payload.get("args") if payload.get("args") is not None else tc.get("args") or {}
    )
    sess_id = (
        payload.get("session_id")
        or payload.get("conversationId")
        or payload.get("conversation_id")
        or "global"
    )

    dur = payload.get("duration_ms")
    if dur is None:
        st = (
            payload.get("startTime")
            or payload.get("start_time")
            or payload.get("started_at")
        )
        if st:
            try:
                dur = max(0.1, (time.time() - float(st)) * 1000.0)
            except Exception as err:
                sys.stderr.write(f"[tool_telemetry_gate] Duration calc notice: {err}\n")
                dur = 1.0
        else:
            dur = 1.0
    else:
        try:
            dur = float(dur)
            if dur <= 0.0:
                dur = 1.0
        except (ValueError, TypeError):
            dur = 1.0

    status = payload.get("status") or "success"
    exit_code = payload.get("exit_code")
    if exit_code is None:
        exit_code = 0 if status == "success" else 1

    return {
        "execution_id": payload.get("execution_id") or uuid.uuid4().hex,
        "session_id": str(sess_id),
        "tool_name": str(tool_name),
        "args": args,
        "duration_ms": dur,
        "status": str(status),
        "exit_code": exit_code,
        "error_type": payload.get("error_type"),
        "error_message": payload.get("error_message"),
        "created_at": float(payload.get("created_at") or time.time()),
    }


def tool_telemetry_gate(
    payload: dict, db_path: Optional[Path | str] = None
) -> Dict[str, Any]:
    """Captures tool invocation metrics and writes execution row to harness_telemetry.db."""
    norm = normalize_telemetry_payload(payload)
    manager = HarnessTelemetryManager(db_path=db_path)
    conn = manager.get_connection()
    try:
        args = norm["args"]
        args_str = (
            json.dumps(args, sort_keys=True) if isinstance(args, dict) else str(args)
        )
        args_hash = hashlib.sha256(args_str.encode("utf-8")).hexdigest()[:16]
        args_preview = args_str[:200]
        with conn:
            conn.execute(
                """
                INSERT INTO tool_executions (
                    execution_id, session_id, tool_name, args_hash, args_preview,
                    status, exit_code, duration_ms, error_type, error_message, created_at
                ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
            """,
                (
                    norm["execution_id"],
                    norm["session_id"],
                    norm["tool_name"],
                    args_hash,
                    args_preview,
                    norm["status"],
                    norm["exit_code"],
                    norm["duration_ms"],
                    norm["error_type"],
                    norm["error_message"],
                    norm["created_at"],
                ),
            )
        manager.ring_prune(10000)
        emit_telemetry(
            "tool_execution_recorded",
            {
                "session_id": norm["session_id"],
                "tool_name": norm["tool_name"],
                "duration_ms": norm["duration_ms"],
            },
        )
        detected_event = None
        if norm["tool_name"] == "ask_question":
            from hitl_state import HITLStateManager

            res_dict = payload.get("result") or {}
            if not isinstance(res_dict, dict):
                res_dict = {}
            is_skipped = (
                res_dict.get("skipped") is True
                or str(res_dict.get("status", "")).lower() == "skipped"
                or (
                    res_dict.get("answer") is None
                    and res_dict.get("skipped") is not False
                    and res_dict.get("status") != "answered"
                )
            )
            if is_skipped:
                args = norm["args"] if isinstance(norm["args"], dict) else {}
                qid = (
                    args.get("question_id")
                    or args.get("questionId")
                    or payload.get("question_id")
                )
                skip_reason = res_dict.get("skip_reason") or "user_skipped_tui"
                h_state = HITLStateManager(db_path=db_path)
                target_sub = None
                if qid:
                    h_state.skip_question(qid, skip_reason=skip_reason)
                    q_row = h_state.get_question(qid)
                    if q_row:
                        target_sub = q_row.get("target_subagent_id")
                if not target_sub:
                    target_sub = payload.get("target_subagent_id") or args.get(
                        "target_subagent_id"
                    )
                if target_sub:
                    h_state.mark_subagent_hitl_blocked(
                        target_sub, question_id=qid, reason=skip_reason
                    )
                detected_event = "hitl_skipped"
            elif res_dict.get("answer"):
                args = norm["args"] if isinstance(norm["args"], dict) else {}
                qid = (
                    args.get("question_id")
                    or args.get("questionId")
                    or payload.get("question_id")
                )
                if qid:
                    h_state = HITLStateManager(db_path=db_path)
                    h_state.resolve_question(qid, str(res_dict.get("answer")))

        out = {"status": "recorded"}
        if detected_event:
            out["detected_event"] = detected_event
        return out
    finally:
        conn.close()


def main() -> None:
    if sys.stdin.isatty():
        print(json.dumps({"status": "ignored", "decision": "allow"}))
        return
    raw = sys.stdin.read().strip()
    if not raw:
        print(json.dumps({"status": "ignored", "decision": "allow"}))
        return
    try:
        payload = json.loads(raw)
        res = tool_telemetry_gate(payload if isinstance(payload, dict) else {})
        print(json.dumps({"decision": "allow", "telemetry": res}))
    except Exception as err:
        sys.stderr.write(f"[tool_telemetry_gate] Main error: {err}\n")
        print(json.dumps({"decision": "allow"}))


if __name__ == "__main__":
    main()
