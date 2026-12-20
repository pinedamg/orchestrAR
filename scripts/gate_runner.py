#!/usr/bin/env python3
"""
Unified In-Memory Gate Runner (2026 Edition)
Runs check_god_files, ui_gate, and code_quality_gate in-process for --pre,
and validate_syntax and agnostic_autofix for --post.
"""

import json
import os
import sys
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
    sys.exit(0)


agnostic_autofix, ast_strict_checks, auto_heal, check_god_files = None, None, None, None
code_quality_gate, grill_me_gate, ui_gate, validate_syntax, payload_utils = None, None, None, None, None
WRITE_TOOLS = frozenset({"write_file", "write_to_file", "replace_file_content", "edit_file", "multi_replace_file_content"})

for mod_name in (
    "agnostic_autofix",
    "ast_strict_checks",
    "auto_heal",
    "check_god_files",
    "code_quality_gate",
    "grill_me_gate",
    "ui_gate",
    "validate_syntax",
    "payload_utils",
):
    try:
        globals()[mod_name] = __import__(mod_name)
    except Exception as err:
        sys.stderr.write(f"Gate runner import notice ({mod_name}): {err}\n")


def extract_arg(d: dict, *keys, default=None):
    if payload_utils:
        return payload_utils.extract_arg(d, *keys, default=default)
    if not isinstance(d, dict):
        return default
    for k in keys:
        if k in d and d[k] is not None:
            return d[k]
    return default


def get_tool_call_info(payload: dict) -> tuple[str, dict]:
    if payload_utils:
        return payload_utils.get_tool_call_info(payload)
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    tool_name = tool_call.get("name") or payload.get("tool_name") or payload.get("name") or ""
    args = tool_call.get("args") or payload.get("args") or payload
    return tool_name, args


def find_target_file(payload: dict) -> str | None:
    if payload_utils:
        return payload_utils.find_target_file(payload)
    tool_name, args = get_tool_call_info(payload)
    return extract_arg(args, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path") or extract_arg(
        payload, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path"
    )


def is_sensitive_path(filepath: str) -> bool:
    if payload_utils:
        return payload_utils.is_sensitive_path(filepath)
    if not filepath:
        return False
    norm = filepath.replace("\\", "/").lower()
    base = os.path.basename(norm)
    parts = [p for p in norm.split("/") if p]
    if base.startswith(".env") or base.endswith(".pem") or base.endswith(".key") or "credentials" in base:
        return True
    if any(p in (".ssh", ".aws", "credentials") for p in parts):
        return True
    return False


def _read_existing_text(target_file: str) -> tuple[str, int]:
    target_path = Path(target_file)
    if is_sensitive_path(target_file) or not target_path.exists():
        return "", 0
    try:
        text = target_path.read_text(errors="ignore")
        return text, len(text.splitlines())
    except Exception as err:
        sys.stderr.write(f"Read target notice: {err}\n")
        return "", 0


def _apply_tool_edit(tool_name: str, args: dict, existing: str) -> str:
    if tool_name in ("write_to_file", "write_file"):
        code = extract_arg(args, "CodeContent", "codeContent", "Content", "content", default="") or ""
        return (existing + "\n" + code) if extract_arg(args, "Append", "append", default=False) else code
    if tool_name in ("replace_file_content", "edit_file"):
        target = extract_arg(args, "TargetContent", "targetContent", "Target", "target", default="") or ""
        repl = extract_arg(args, "ReplacementContent", "replacementContent", "Replacement", "replacement", default="") or ""
        if target and target in existing:
            return existing.replace(target, repl)
        delta = max(0, (len(repl.splitlines()) if repl else 0) - (len(target.splitlines()) if target else 0))
        return existing + ("\n" * delta)
    return existing


def get_file_contents(tool_name: str, args: dict, payload: dict | None = None) -> tuple[str, str, str, int]:
    if payload_utils:
        return payload_utils.get_file_contents(tool_name, args, payload)
    payload = payload or {}
    keys = ("TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path")
    target_file = extract_arg(args, *keys) or extract_arg(payload, *keys) or find_target_file(payload) or ""
    if not target_file:
        return "", "", "", 0
    existing_content, existing_lines = _read_existing_text(target_file)
    prospective_content = _apply_tool_edit(tool_name, args, existing_content)
    return target_file, existing_content, prospective_content, existing_lines


def _format_god_file_deny(target_file: str, violations: list[str]) -> dict:
    reasons = "; ".join(violations)
    ast_only = bool(violations) and all(
        "catch-all" in v.lower() or "except" in v.lower() or "exceeds 25 lines" in v.lower() for v in violations
    )
    prefix = "🛡️ CODE QUALITY GATE" if ast_only else "🛡️ ANTI-GOD-FILE GATE"
    reason = f"{prefix}: Blocked edit on '{os.path.basename(target_file)}'. {reasons}"
    if auto_heal and not ast_only:
        resolutions = auto_heal.get_resolutions_for_error(f"File exceeds 400 lines (God File Violation) {reasons}")
        if resolutions:
            reason = f"{reason} -> {'; '.join(resolutions)}"
    return {"decision": "deny", "reason": reason}


def run_god_files_gate(target_file: str, prospective: str, existing_lines: int, is_new_file: bool | None = None) -> dict:
    if not check_god_files or not target_file or not check_god_files.is_code_file(target_file):
        return {"decision": "allow"}
    try:
        analysis = check_god_files.evaluate_content(prospective, target_file, existing_lines, is_new_file=is_new_file)
    except Exception as err:
        sys.stderr.write(f"check_god_files evaluate notice: {err}\n")
        reason = f"🛡️ ANTI-GOD-FILE GATE: Error analyzing '{os.path.basename(target_file)}': {err}"
        if auto_heal:
            resolutions = auto_heal.get_resolutions_for_error("File exceeds 400 lines (God File Violation)")
            if resolutions:
                reason = f"{reason} -> {'; '.join(resolutions)}"
        return {"decision": "deny", "reason": reason}
    if analysis.get("status") == "REJECT":
        return _format_god_file_deny(target_file, analysis.get("violations", []))
    return {"decision": "allow"}


def run_ui_gate(payload: dict, target_file: str, existing_lines: int, prospective_lines: int) -> dict:
    if not ui_gate:
        return {"decision": "allow"}
    if not target_file or not ui_gate.is_ui_file(target_file):
        return {"decision": "allow"}

    # D-02: If target_file exists on disk and added lines <= 30, allow modification without blocking
    if Path(target_file).exists():
        line_delta = max(0, prospective_lines - existing_lines)
        if line_delta <= 30:
            return {"decision": "allow"}

    extra_paths = payload.get("workspacePaths", [])
    if ui_gate.has_mockup_or_design(target_file, extra_paths):
        return {"decision": "allow"}

    error_msg = "ERROR: UI Gate - Mockup or design document required before modifying frontend (delta > 30 lines or new file)"
    if auto_heal:
        resolutions = auto_heal.get_resolutions_for_error(error_msg)
        if resolutions:
            error_msg = f"{error_msg} -> {'; '.join(resolutions)}"
    sys.stderr.write(f"{error_msg}\n")
    return {"decision": "deny", "reason": error_msg}


def run_code_quality_gate(target_file: str, existing: str, prospective: str, is_new_file: bool | None = None) -> dict:
    if not code_quality_gate:
        return {"decision": "allow"}
    if not target_file:
        return {"decision": "allow"}

    try:
        violations, warnings = code_quality_gate.analyze_code(target_file, existing, prospective, is_new_file=is_new_file)
    except Exception as err:
        sys.stderr.write(f"code_quality_gate evaluate notice: {err}\n")
        return {"decision": "allow"}

    if violations:
        reason = f"🛡️ CODE QUALITY GATE: Empty catch-all blocked: {'; '.join(violations)}"
        if auto_heal:
            resolutions = auto_heal.get_resolutions_for_error("; ".join(violations))
            if resolutions:
                reason = f"{reason} -> {'; '.join(resolutions)}"
        sys.stderr.write(f"{reason}\n")
        return {"decision": "deny", "reason": reason}

    for w in warnings:
        sys.stderr.write(f"⚠️ CODE QUALITY WARNING: {w}\n")
    return {"decision": "allow"}


def run_tdd_red_lock_gate(tool_name: str, target_file: str, conv_id: str, strict_active: bool) -> dict:
    if not ast_strict_checks or not target_file or (tool_name and tool_name not in WRITE_TOOLS):
        return {"decision": "allow"}
    deny_res = ast_strict_checks.check_tdd_red_lock(target_file, conv_id, strict_active)
    return deny_res if deny_res else {"decision": "allow"}


def _check_immutable_or_sensitive(target_file: str) -> dict | None:
    if not target_file:
        return None
    if is_sensitive_path(target_file):
        return {
            "decision": "deny",
            "reason": f"🛡️ HARNESS HARD BLOCK: Access to sensitive path or credentials is strictly forbidden: {os.path.basename(target_file)}",
        }
    norm = target_file.replace("\\", "/").lower()
    forbidden = ("/node_modules/", "/vendor/", "/.next/", "/dist/", "/.git/")
    if any(seg in norm or norm.startswith(seg.lstrip("/")) for seg in forbidden):
        return {
            "decision": "deny",
            "reason": f"🛡️ HARNESS HARD BLOCK: Modifying third-party dependencies or build artifacts is strictly forbidden: {os.path.basename(target_file)}",
        }
    return None


def _resolve_caller_role(payload: dict) -> str | None:
    role = payload.get("callerRole") or payload.get("caller_role") or payload.get("subagentRole") or payload.get("subagent_role")
    if role:
        return role
    conv_id = payload.get("conversationId") or payload.get("conversation_id")
    if not conv_id:
        return None
    try:
        from harness_state import HarnessStateManager

        active_locks = HarnessStateManager().get_active_locks()
        return active_locks.get(str(conv_id), {}).get("role")
    except Exception as err:
        sys.stderr.write(f"Role lookup notice: {err}\n")
        return None


def _check_role_write_policy(caller_role: str | None, target_file: str) -> dict | None:
    if not caller_role or not target_file:
        return None
    norm_file, ext = target_file.replace("\\", "/"), Path(target_file).suffix.lower()
    if caller_role in ("health-auditor", "tech-researcher"):
        return {
            "decision": "deny",
            "reason": f"🛡️ HARNESS ROLE WRITE GATE: '{caller_role}' is strictly read-only. File modifications are prohibited.",
        }
    if caller_role == "schema-designer":
        valid = norm_file.startswith("docs/") or "/docs/" in norm_file or "schemas" in norm_file
        if not valid or ext not in (".md", ".dbml", ".sql", ".html"):
            return {
                "decision": "deny",
                "reason": "🛡️ HARNESS ROLE WRITE GATE: 'schema-designer' can only modify .md/.dbml/.sql/.html under docs/ or schemas/.",
            }
    elif caller_role == "product-lead":
        valid = norm_file.startswith("docs/plans/") or "/docs/plans/" in norm_file or "plans/" in norm_file
        if not valid or ext != ".md":
            return {"decision": "deny", "reason": "🛡️ HARNESS ROLE WRITE GATE: 'product-lead' can only modify .md files under docs/plans/."}
    elif caller_role == "test-builder" and "test" not in norm_file and "spec" not in norm_file:
        return {"decision": "deny", "reason": "🛡️ HARNESS ROLE WRITE GATE: 'test-builder' can only modify test/spec files."}
    return None


def _record_write_invocation(conv_id: str, tool_name: str, target_file: str, decision: str) -> None:
    try:
        from harness_state import HarnessStateManager

        HarnessStateManager().record_tool_invocation(
            conv_id, tool_name or "write_file", os.path.basename(target_file)[:16] if target_file else "file", "write", decision
        )
    except Exception as err:
        sys.stderr.write(f"Record write invocation notice: {err}\n")


def handle_pre(payload: dict):
    tool_name, args = get_tool_call_info(payload)
    target_file, existing, prospective, existing_lines = get_file_contents(tool_name, args, payload)
    conv_id = str(payload.get("conversationId") or payload.get("conversation_id") or "global")
    is_new_file = ((not Path(target_file).exists()) or (existing_lines == 0)) if target_file else None
    strict_active = (
        ast_strict_checks.is_strict_ast_active(target_file, existing_lines, existing, is_new_file=is_new_file)
        if (ast_strict_checks and target_file)
        else False
    )
    prospective_lines = len(prospective.splitlines()) if prospective else 0
    for block in (_check_immutable_or_sensitive(target_file), _check_role_write_policy(_resolve_caller_role(payload), target_file)):
        if block:
            print(json.dumps(block))
            return
    if grill_me_gate:
        gm_res = grill_me_gate.check_grill_me_gate(payload)
        if gm_res.get("decision") == "deny":
            print(json.dumps({"decision": "deny", "reason": gm_res.get("reason", "Blocked by Grill-Me gate")}))
            return
    for check in (
        lambda: run_tdd_red_lock_gate(tool_name, target_file, conv_id, strict_active),
        lambda: run_god_files_gate(target_file, prospective, existing_lines, is_new_file=is_new_file),
        lambda: run_ui_gate(payload, target_file, existing_lines, prospective_lines),
    ):
        res = check()
        if res.get("decision") == "deny":
            print(json.dumps(res))
            return
    res = run_code_quality_gate(target_file, existing, prospective, is_new_file=is_new_file)
    _record_write_invocation(conv_id, tool_name, target_file, res.get("decision", "allow"))
    print(json.dumps(res if res.get("decision") == "deny" else {"decision": "allow"}))


def _run_post_syntax_check(payload: dict) -> tuple[bool, str]:
    if not validate_syntax:
        return True, ""
    try:
        target_file = validate_syntax.find_target_file(payload)
        if not target_file:
            return True, ""
        p = Path(target_file)
        ok, err_msg = validate_syntax.validate_file(p)
        if not ok:
            auto_heal_output = validate_syntax.trigger_auto_heal(err_msg)
            report = f"Syntax check failed for {p.name}: {err_msg}"
            if auto_heal_output:
                report += f"\nAuto-heal suggestion:\n{auto_heal_output}"
            sys.stderr.write(f"\n❌ [PostToolUse] {report}\n")
            return False, report
    except Exception as e:
        sys.stderr.write(f"validate_syntax notice: {e}\n")
    return True, ""


def _run_post_autofix(payload: dict) -> None:
    if not agnostic_autofix:
        return
    try:
        target_file = agnostic_autofix.find_target_file(payload)
        if target_file and Path(target_file).is_file():
            _, msg = agnostic_autofix.detect_and_fix(Path(target_file))
            sys.stderr.write(f"[AutoFix] {msg}\n")
    except Exception as e:
        sys.stderr.write(f"agnostic_autofix notice: {e}\n")


def handle_post(payload: dict):
    syntax_ok, syntax_error_report = _run_post_syntax_check(payload)
    if syntax_ok:
        _run_post_autofix(payload)
    else:
        print(json.dumps({"decision": "block", "reason": syntax_error_report}))
        sys.exit(1)
    print(json.dumps({}))
    sys.exit(0)


def main():
    mode = "pre" if "--pre" in sys.argv else ("post" if "--post" in sys.argv else None)
    if not mode:
        print(json.dumps({"decision": "allow"}))
        sys.exit(0)

    try:
        if sys.stdin.isatty():
            payload = {}
        else:
            raw = sys.stdin.read().strip()
            payload = json.loads(raw) if raw else {}
    except Exception as err:
        sys.stderr.write(f"Stdin JSON parse notice: {err}\n")
        payload = {}

    if mode == "pre":
        handle_pre(payload)
    elif mode == "post":
        handle_post(payload)


if __name__ == "__main__":
    main()
