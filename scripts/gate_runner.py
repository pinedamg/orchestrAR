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


agnostic_autofix, auto_heal, check_god_files = None, None, None
code_quality_gate, ui_gate, validate_syntax, payload_utils = None, None, None, None

for mod_name in ("agnostic_autofix", "auto_heal", "check_god_files", "code_quality_gate", "ui_gate", "validate_syntax", "payload_utils"):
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
    return (
        extract_arg(args, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path") or
        extract_arg(payload, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path")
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


def get_file_contents(tool_name: str, args: dict, payload: dict | None = None) -> tuple[str, str, str, int]:
    if payload_utils:
        return payload_utils.get_file_contents(tool_name, args, payload)
    payload = payload or {}
    target_file = (
        extract_arg(args, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path") or
        extract_arg(payload, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path") or
        find_target_file(payload) or
        ""
    )
    if not target_file:
        return "", "", "", 0

    target_path = Path(target_file)
    existing_content = ""
    existing_lines = 0
    if not is_sensitive_path(target_file) and target_path.exists():
        try:
            existing_content = target_path.read_text(errors="ignore")
            existing_lines = len(existing_content.splitlines())
        except Exception as err:
            sys.stderr.write(f"Read target notice: {err}\n")

    prospective_content = existing_content
    if tool_name in ("write_to_file", "write_file"):
        code_content = extract_arg(args, "CodeContent", "codeContent", "Content", "content", default="") or ""
        is_append = bool(extract_arg(args, "Append", "append", default=False))
        if is_append:
            prospective_content = existing_content + "\n" + code_content
        else:
            prospective_content = code_content
    elif tool_name in ("replace_file_content", "edit_file"):
        target = extract_arg(args, "TargetContent", "targetContent", "Target", "target", default="") or ""
        replacement = extract_arg(args, "ReplacementContent", "replacementContent", "Replacement", "replacement", default="") or ""
        if target and target in existing_content:
            prospective_content = existing_content.replace(target, replacement)
        else:
            target_lines = len(target.splitlines()) if target else 0
            repl_lines = len(replacement.splitlines()) if replacement else 0
            delta = max(0, repl_lines - target_lines)
            prospective_content = existing_content + ("\n" * delta)

    return target_file, existing_content, prospective_content, existing_lines


def run_god_files_gate(target_file: str, prospective: str, existing_lines: int) -> dict:
    if not check_god_files:
        return {"decision": "allow"}
    if not target_file or not check_god_files.is_code_file(target_file):
        return {"decision": "allow"}

    try:
        analysis = check_god_files.evaluate_content(prospective, target_file, existing_lines)
    except Exception as err:
        sys.stderr.write(f"check_god_files evaluate notice: {err}\n")
        reason = f"🛡️ ANTI-GOD-FILE GATE: Error analyzing '{os.path.basename(target_file)}': {err}"
        if auto_heal:
            resolutions = auto_heal.get_resolutions_for_error("File exceeds 400 lines (God File Violation)")
            if resolutions:
                reason = f"{reason} -> {'; '.join(resolutions)}"
        return {"decision": "deny", "reason": reason}

    if analysis.get("status") == "REJECT":
        reasons = "; ".join(analysis.get("violations", []))
        reason = f"🛡️ ANTI-GOD-FILE GATE: Blocked edit on '{os.path.basename(target_file)}'. {reasons}"
        if auto_heal:
            query = f"File exceeds 400 lines (God File Violation) {reasons}"
            resolutions = auto_heal.get_resolutions_for_error(query)
            if resolutions:
                reason = f"{reason} -> {'; '.join(resolutions)}"
        return {
            "decision": "deny",
            "reason": reason,
        }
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


def run_code_quality_gate(target_file: str, existing: str, prospective: str) -> dict:
    if not code_quality_gate:
        return {"decision": "allow"}
    if not target_file:
        return {"decision": "allow"}

    try:
        violations, warnings = code_quality_gate.analyze_code(target_file, existing, prospective)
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


def handle_pre(payload: dict):
    tool_name, args = get_tool_call_info(payload)
    target_file, existing, prospective, existing_lines = get_file_contents(tool_name, args, payload)

    # Sensitive Path Blocker (Read / Write protection for .env, .ssh, .aws, *.pem, *.key, credentials)
    if target_file and is_sensitive_path(target_file):
        print(json.dumps({
            "decision": "deny",
            "reason": f"🛡️ HARNESS HARD BLOCK: Access to sensitive path or credentials is strictly forbidden: {os.path.basename(target_file)}"
        }))
        return

    # 0. Immutable Dependency & Build Artifact Gate
    if target_file:
        normalized_path = target_file.replace("\\", "/").lower()
        forbidden_segments = ("/node_modules/", "/vendor/", "/.next/", "/dist/", "/.git/")
        if any(seg in normalized_path for seg in forbidden_segments) or any(normalized_path.startswith(seg.lstrip("/")) for seg in forbidden_segments):
            print(json.dumps({
                "decision": "deny",
                "reason": f"🛡️ HARNESS HARD BLOCK: Modifying third-party dependencies or build artifacts is strictly forbidden: {os.path.basename(target_file)}"
            }))
            return

    # Role-Based Write Whitelist
    caller_role = payload.get("callerRole") or payload.get("caller_role") or payload.get("subagentRole") or payload.get("subagent_role")
    if not caller_role:
        try:
            from harness_state import HarnessStateManager
            mgr = HarnessStateManager()
            conv_id = payload.get("conversationId") or payload.get("conversation_id")
            if conv_id:
                active_locks = mgr.get_active_locks()
                if str(conv_id) in active_locks:
                    caller_role = active_locks[str(conv_id)].get("role")
        except Exception as err:
            sys.stderr.write(f"Role lookup notice: {err}\n")

    if caller_role and target_file:
        norm_file = target_file.replace("\\", "/")
        if caller_role in ("health-auditor", "tech-researcher"):
            print(json.dumps({
                "decision": "deny",
                "reason": f"🛡️ HARNESS ROLE WRITE GATE: '{caller_role}' is strictly read-only. File modifications are prohibited."
            }))
            return
        elif caller_role == "schema-designer":
            ext = Path(target_file).suffix.lower()
            is_valid_dir = norm_file.startswith("docs/") or "/docs/" in norm_file or "schemas" in norm_file
            if not is_valid_dir or ext not in (".md", ".dbml", ".sql", ".html"):
                print(json.dumps({
                    "decision": "deny",
                    "reason": f"🛡️ HARNESS ROLE WRITE GATE: 'schema-designer' can only modify .md/.dbml/.sql/.html under docs/ or schemas/."
                }))
                return
        elif caller_role == "product-lead":
            ext = Path(target_file).suffix.lower()
            is_valid_dir = norm_file.startswith("docs/plans/") or "/docs/plans/" in norm_file or "plans/" in norm_file
            if not is_valid_dir or ext != ".md":
                print(json.dumps({
                    "decision": "deny",
                    "reason": f"🛡️ HARNESS ROLE WRITE GATE: 'product-lead' can only modify .md files under docs/plans/."
                }))
                return
        elif caller_role == "test-builder":
            if "test" not in norm_file and "spec" not in norm_file:
                print(json.dumps({
                    "decision": "deny",
                    "reason": f"🛡️ HARNESS ROLE WRITE GATE: 'test-builder' can only modify test/spec files."
                }))
                return

    # 1. check_god_files
    res = run_god_files_gate(target_file, prospective, existing_lines)
    if res.get("decision") == "deny":
        print(json.dumps(res))
        return

    # 2. ui_gate
    prospective_lines = len(prospective.splitlines()) if prospective else 0
    res = run_ui_gate(payload, target_file, existing_lines, prospective_lines)
    if res.get("decision") == "deny":
        print(json.dumps(res))
        return

    # 3. code_quality_gate
    res = run_code_quality_gate(target_file, existing, prospective)
    conv_id = str(payload.get("conversationId") or payload.get("conversation_id") or "global")
    try:
        from harness_state import HarnessStateManager
        HarnessStateManager().record_tool_invocation(
            conv_id, tool_name or "write_file", os.path.basename(target_file)[:16] if target_file else "file",
            "write", res.get("decision", "allow")
        )
    except Exception as err:
        sys.stderr.write(f"Record write invocation notice: {err}\n")
    if res.get("decision") == "deny":
        print(json.dumps(res))
        return

    print(json.dumps({"decision": "allow"}))


def handle_post(payload: dict):
    syntax_ok = True
    syntax_error_report = ""

    # 1. validate_syntax
    if validate_syntax:
        try:
            target_file = validate_syntax.find_target_file(payload)
            if target_file:
                p = Path(target_file)
                ok, err_msg = validate_syntax.validate_file(p)
                if not ok:
                    syntax_ok = False
                    auto_heal_output = validate_syntax.trigger_auto_heal(err_msg)
                    syntax_error_report = f"Syntax check failed for {p.name}: {err_msg}"
                    if auto_heal_output:
                        syntax_error_report += f"\nAuto-heal suggestion:\n{auto_heal_output}"
                    sys.stderr.write(f"\n❌ [PostToolUse] {syntax_error_report}\n")
        except Exception as e:
            sys.stderr.write(f"validate_syntax notice: {e}\n")

    # 2. agnostic_autofix
    if agnostic_autofix and syntax_ok:
        try:
            target_file_af = agnostic_autofix.find_target_file(payload)
            if target_file_af:
                p_af = Path(target_file_af)
                if p_af.is_file():
                    ok_af, msg_af = agnostic_autofix.detect_and_fix(p_af)
                    sys.stderr.write(f"[AutoFix] {msg_af}\n")
        except Exception as e:
            sys.stderr.write(f"agnostic_autofix notice: {e}\n")

    if not syntax_ok:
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
