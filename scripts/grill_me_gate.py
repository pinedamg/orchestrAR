#!/usr/bin/env python3
"""Interactive ambiguity gate ('Grill-Me') with WAL resolution persistence (EPIC-1 Slice 1.5)."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import sqlite3
import sys
import time
import uuid
from pathlib import Path
from typing import Any

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from harness_state import HarnessStateManager  # noqa: E402

AMBIGUITY_THRESHOLD = 0.60
PROMPT_KEYS = ("Prompt", "prompt", "task", "description", "user_prompt")
VAGUE_TERMS = (
    "improve",
    "fix",
    "handle",
    "make better",
    "update",
    "refactor",
    "clean up",
    "optimize",
    "enhance",
    "better",
    "somehow",
    "fix it",
    "make it",
    "things",
    "stuff",
)
CRITERIA_TERMS = (
    "test",
    "tests",
    "unittest",
    "pytest",
    "assert",
    "expect",
    "return",
    "returning",
    "criteria",
    "must",
    "verify",
    "spec",
    "contract",
    "should",
    "401",
    "schema",
    "pass",
    "passes",
)
PATH_RE = re.compile(r"(?:scripts|tests|docs|src|app)/[\w./-]+|[\w.-]+\.(?:py|ts|tsx|js|jsx|md|json|sql|dbml)\b")


def _log_telemetry(event: str, status: str, **context: Any) -> None:
    sys.stderr.write(json.dumps({"event": event, "status": status, "context": context, "ts": time.time()}) + "\n")


def _hash_prompt(prompt: str) -> str:
    return hashlib.sha256(prompt.strip().encode("utf-8")).hexdigest()


def _evaluate_signals(text: str, context: dict[str, Any] | None) -> tuple[float, list[str]]:
    lowered, words = text.lower(), text.split()
    vague_hits = [t for t in VAGUE_TERMS if re.search(rf"\b{re.escape(t)}\b", lowered)]
    has_path = bool(PATH_RE.findall(text) or (context and (context.get("target_file") or context.get("files"))))
    has_criteria = bool(
        [t for t in CRITERIA_TERMS if re.search(rf"\b{re.escape(t)}\b", lowered)] or (context and context.get("acceptance_criteria"))
    )
    score, reasons = 0.35, []
    if len(text) < 60 or len(words) < 8:
        score += 0.25
        reasons.append("prompt_too_short")
    if vague_hits:
        score += min(0.30, 0.15 * len(vague_hits))
        reasons.append(f"vague_verbs:{','.join(vague_hits[:4])}")
    score += -0.25 if has_path else 0.25
    if not has_path:
        reasons.append("missing_target_path")
    score += -0.20 if has_criteria else 0.20
    if not has_criteria:
        reasons.append("missing_acceptance_criteria")
    return score, reasons


def score_ambiguity(prompt: str, context: dict[str, Any] | None = None) -> dict[str, Any]:
    """Score prompt ambiguity in [0.0, 1.0]; >= 0.60 triggers the Grill-Me gate."""
    score, reasons = _evaluate_signals((prompt or "").strip(), context)
    final_score = round(max(0.0, min(1.0, score)), 4)
    return {"score": final_score, "ambiguous": final_score >= AMBIGUITY_THRESHOLD, "reasons": reasons}


def _first_prompt_value(mapping: dict[str, Any]) -> str:
    for key in PROMPT_KEYS:
        val = mapping.get(key)
        if isinstance(val, str) and val.strip():
            return val
        if val and not isinstance(val, (dict, list, bool)):
            return str(val)
    return ""


def _get_tool_call_and_args(payload: dict[str, Any]) -> tuple[str, dict[str, Any]]:
    tool_call = payload.get("toolCall") if isinstance(payload.get("toolCall"), dict) else payload.get("tool_call")
    tool_call = tool_call if isinstance(tool_call, dict) else {}
    tool_name = str(tool_call.get("name") or payload.get("tool_name") or "")
    args = tool_call.get("args") if isinstance(tool_call.get("args"), dict) else payload.get("args")
    return tool_name, (args if isinstance(args, dict) else {})


def _extract_target_path(args: dict[str, Any], payload: dict[str, Any]) -> str:
    for container in (args, payload):
        for key in ("TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path"):
            val = container.get(key)
            if isinstance(val, str) and val.strip():
                return val.replace("\\", "/")
    return ""


def _is_gated_target(payload: dict[str, Any]) -> bool:
    if not _extract_prompt(payload).strip():
        return False
    if _first_prompt_value(payload):
        return True
    tool_name, args = _get_tool_call_and_args(payload)
    if tool_name in ("write_file", "write_to_file", "edit_file", "replace_file_content"):
        path = _extract_target_path(args, payload)
        if (
            ((path.startswith("docs/plans/") or "/docs/plans/" in path) and path.endswith(".md"))
            or ((path.startswith("scripts/") or "/scripts/" in path) and path.endswith(".py"))
            or path.startswith("src/")
            or "/src/" in path
        ):
            return True
    if tool_name == "invoke_subagent":
        gated_roles = {"code-engineer", "product-lead"}
        if str(args.get("TypeName") or args.get("typeName") or "") in gated_roles:
            return True
        subs = args.get("Subagents") if isinstance(args.get("Subagents"), list) else args.get("subagents")
        if isinstance(subs, list):
            return any(isinstance(s, dict) and (s.get("TypeName") or s.get("typeName")) in gated_roles for s in subs)
    return bool(payload.get("target_file"))


def _extract_prompt(payload: dict[str, Any]) -> str:
    top_prompt = _first_prompt_value(payload)
    if top_prompt:
        return top_prompt
    _, args = _get_tool_call_and_args(payload)
    arg_prompt = _first_prompt_value(args)
    if arg_prompt:
        return arg_prompt
    subs = args.get("Subagents") if isinstance(args.get("Subagents"), list) else args.get("subagents")
    for sub in subs if isinstance(subs, list) else []:
        if isinstance(sub, dict):
            sub_prompt = _first_prompt_value(sub)
            if sub_prompt:
                return sub_prompt
    return ""


def _is_resolved(full_hash: str, session_id: str, db_path: Path | str | None = None) -> bool:
    mgr = HarnessStateManager(Path(db_path) if db_path is not None else None)
    conn, short_hash = mgr.get_connection(), full_hash[:16]
    try:
        sql = (
            "SELECT 1 FROM grill_me_resolutions WHERE prompt_hash IN (?, ?) AND session_id = ? LIMIT 1;"
            if session_id
            else "SELECT 1 FROM grill_me_resolutions WHERE prompt_hash IN (?, ?) LIMIT 1;"
        )
        params = (full_hash, short_hash, session_id) if session_id else (full_hash, short_hash)
        return conn.execute(sql, params).fetchone() is not None
    except sqlite3.Error as err:
        _log_telemetry("grill_me_lookup", "error", error_type=type(err).__name__)
        return False
    finally:
        conn.close()


def record_grill_me_resolution(
    prompt: str,
    session_id: str,
    ambiguity_score: float,
    answers: dict[str, Any] | list[Any],
    resolved_by: str = "user",
    db_path: Path | str | None = None,
) -> str:
    """Persist an answered Grill-Me resolution in SQLite WAL."""
    res_id, p_hash = f"grill-{uuid.uuid4().hex[:12]}", _hash_prompt(prompt)
    conn = HarnessStateManager(Path(db_path) if db_path is not None else None).get_connection()
    try:
        with conn:
            conn.execute(
                "INSERT INTO grill_me_resolutions (resolution_id, prompt_hash, session_id, ambiguity_score, answers_json, resolved_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?);",
                (res_id, p_hash, session_id or "default", float(ambiguity_score), json.dumps(answers), resolved_by, time.time()),
            )
    finally:
        conn.close()
    _log_telemetry("grill_me_recorded", "ok", resolution_id=res_id, session_id=session_id)
    return res_id


def _gate_result(
    allowed: bool,
    decision: str,
    bypassed: bool,
    requires: bool,
    score: float,
    reasons: list[str],
    resolved: bool = False,
    reason: str | None = None,
) -> dict[str, Any]:
    out: dict[str, Any] = {
        "allowed": allowed,
        "decision": decision,
        "bypassed": bypassed,
        "requires_grill_me": requires,
        "ambiguous": not allowed,
        "score": score,
        "reasons": reasons,
    }
    if resolved:
        out["resolved"] = True
    if reason:
        out["reason"] = reason
    return out


def check_grill_me_gate(payload: dict[str, Any], mode: str = "interactive", db_path: Path | str | None = None) -> dict[str, Any]:
    """Evaluate Grill-Me ambiguity gate for plans, code writes, subagent spawns, or direct prompts."""
    if mode == "autonomous" or os.environ.get("ORCHESTRAR_MODE") == "autonomous":
        _log_telemetry("grill_me_check", "bypassed", mode="autonomous")
        return _gate_result(True, "allow", True, False, 0.0, [])
    if not _is_gated_target(payload):
        return _gate_result(True, "allow", False, False, 0.0, [])
    prompt = _extract_prompt(payload)
    session_id = str(payload.get("session_id") or payload.get("conversationId") or "")
    context = payload.get("context") if isinstance(payload.get("context"), dict) else None
    if _is_resolved(_hash_prompt(prompt), session_id, db_path):
        _log_telemetry("grill_me_check", "resolved", session_id=session_id)
        return _gate_result(True, "allow", False, False, 0.0, [], resolved=True)
    res = score_ambiguity(prompt, context)
    if res["ambiguous"]:
        _log_telemetry("grill_me_check", "deny", score=res["score"], session_id=session_id)
        reason = f"🛡️ GRILL-ME GATE: Ambiguity score {res['score']:.2f} >= {AMBIGUITY_THRESHOLD:.2f} ({', '.join(res['reasons'])})."
        return _gate_result(False, "deny", False, True, res["score"], res["reasons"], reason=reason)
    _log_telemetry("grill_me_check", "allow", score=res["score"], session_id=session_id)
    return _gate_result(True, "allow", False, False, res["score"], res["reasons"])


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="orchestrAR Grill-Me ambiguity gate")
    parser.add_argument("--prompt", default="", help="Prompt text to score")
    parser.add_argument("--session-id", default="", help="Session identifier")
    parser.add_argument("--mode", default="interactive", help="interactive or autonomous")
    parser.add_argument("--db", default=None, help="Path to harness.db")
    args = parser.parse_args(argv)
    result = check_grill_me_gate({"prompt": args.prompt, "session_id": args.session_id}, mode=args.mode, db_path=args.db)
    sys.stdout.write(json.dumps(result) + "\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
