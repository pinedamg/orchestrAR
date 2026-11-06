#!/usr/bin/env python3
"""
UI Gate - Design & Mockup Enforcement Hook (2026 Edition)
Enforces that UI files (.dart, .tsx, .vue, .swift, .kt, or in screens/ui/views/components)
cannot be modified or created without an existing design/mockup document (*mockup*.md, *design*.md, *ui-plan*.md)
in the project root or in docs/.
"""

import fnmatch
import json
import os
import sys
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

try:
    import payload_utils
except Exception as err:
    payload_utils = None
    sys.stderr.write(f"UI Gate payload_utils import notice: {err}\n")

UI_EXTENSIONS = {".dart", ".tsx", ".jsx", ".vue", ".swift", ".kt"}
UI_PATH_PATTERNS = ["lib/screens", "lib/ui", "src/views", "src/components"]
DOC_PATTERNS = ["*mockup*.md", "*design*.md", "*ui-plan*.md"]


def is_ui_file(filepath: str) -> bool:
    if not filepath:
        return False
    path_norm = filepath.replace("\\", "/")
    ext = os.path.splitext(path_norm)[1].lower()
    if ext in UI_EXTENSIONS:
        return True
    for pattern in UI_PATH_PATTERNS:
        if pattern in path_norm:
            return True
    return False


def file_matches_design(filename_or_path: str) -> bool:
    norm = filename_or_path.replace("\\", "/").lower()
    base = os.path.basename(norm)
    for pat in DOC_PATTERNS:
        pat_lower = pat.lower()
        if (
            fnmatch.fnmatch(base, pat_lower)
            or fnmatch.fnmatch(norm, pat_lower)
            or fnmatch.fnmatch(norm, f"*/{pat_lower}")
            or (pat_lower.endswith("*.md") and pat_lower.split("/*")[0] in norm and norm.endswith(".md"))
        ):
            return True
    return False


def has_mockup_or_design(filepath: str, extra_paths: list[str] | None = None) -> bool:
    try:
        p = Path(filepath).resolve()
    except Exception as err:
        sys.stderr.write(f"Resolve path notice: {err}\n")
        p = Path.cwd().resolve()

    dirs_to_check: list[Path] = []

    # 1. Walk up from filepath parent
    curr = p if p.is_dir() else p.parent
    while True:
        if curr in (Path("/"), Path("/home"), Path("/tmp")):
            break
        dirs_to_check.append(curr)
        if (curr / ".git").exists():
            break
        if curr == curr.parent:
            break
        curr = curr.parent

    # 2. Add extra paths (e.g. workspacePaths)
    if extra_paths:
        for ep in extra_paths:
            try:
                ep_p = Path(ep).resolve()
                if ep_p.is_dir() and ep_p not in dirs_to_check and ep_p not in (Path("/"), Path("/home"), Path("/tmp")):
                    dirs_to_check.append(ep_p)
            except Exception as err:
                sys.stderr.write(f"Extra path notice: {err}\n")

    # Check candidate directories
    for d in dirs_to_check:
        # Check files directly in directory
        try:
            for item in d.iterdir():
                if item.is_file() and file_matches_design(item.name):
                    return True
        except Exception as err:
            sys.stderr.write(f"Iterdir notice: {err}\n")

        # Check docs/ directory if present
        docs_dir = d / "docs"
        if docs_dir.is_dir():
            try:
                for item in docs_dir.rglob("*.md"):
                    rel = item.relative_to(d).as_posix()
                    if item.is_file() and (file_matches_design(item.name) or file_matches_design(rel)):
                        return True
            except Exception as err:
                sys.stderr.write(f"Docs rglob notice: {err}\n")

        # Check plans/ directory if present
        plans_dir = d / "plans"
        if plans_dir.is_dir():
            try:
                for item in plans_dir.rglob("*.md"):
                    rel = item.relative_to(d).as_posix()
                    if item.is_file() and (file_matches_design(item.name) or file_matches_design(rel)):
                        return True
            except Exception as err:
                sys.stderr.write(f"Plans rglob notice: {err}\n")

    return False


def main():
    if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
        sys.exit(0)
    target_file = ""
    extra_paths: list[str] = []
    is_hook_payload = False
    payload: dict = {}

    # Check CLI arguments
    for arg in sys.argv[1:]:
        if arg.startswith("--file="):
            target_file = arg.split("=", 1)[1]
        elif not arg.startswith("-") and not target_file:
            target_file = arg

    # If no file in arguments, inspect stdin
    if not target_file and not sys.stdin.isatty():
        try:
            stdin_content = sys.stdin.read().strip()
            if stdin_content:
                if stdin_content.startswith("{"):
                    try:
                        payload = json.loads(stdin_content)
                        is_hook_payload = True
                        extra_paths = payload.get("workspacePaths", [])
                        if payload_utils:
                            target_file = payload_utils.find_target_file(payload) or ""
                        else:
                            tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
                            t_args = tool_call.get("args") or payload.get("args") or {}
                            target_file = (
                                t_args.get("TargetFile") or t_args.get("targetFile") or t_args.get("target_file") or
                                t_args.get("filePath") or t_args.get("file_path") or t_args.get("Path") or t_args.get("path") or
                                payload.get("TargetFile") or payload.get("targetFile") or payload.get("target_file") or
                                payload.get("filePath") or payload.get("file_path") or payload.get("Path") or payload.get("path") or ""
                            )
                    except Exception as err:
                        sys.stderr.write(f"Payload parse notice: {err}\n")
                if not target_file and not is_hook_payload:
                    target_file = stdin_content
        except Exception as err:
            sys.stderr.write(f"Stdin read notice: {err}\n")

    if not target_file:
        if is_hook_payload:
            print(json.dumps({"decision": "allow"}))
        sys.exit(0)

    if not is_ui_file(target_file):
        if is_hook_payload:
            print(json.dumps({"decision": "allow"}))
        sys.exit(0)

    # D-02: If target_file exists on disk, allow modification only if line_delta <= 30
    if Path(target_file).exists():
        line_delta = 0
        if is_hook_payload:
            try:
                if payload_utils:
                    tool_name, t_args = payload_utils.get_tool_call_info(payload)
                    _, _, prospective_content, existing_lines = payload_utils.get_file_contents(tool_name, t_args, payload)
                    prospective_lines = len(prospective_content.splitlines()) if prospective_content else existing_lines
                    line_delta = max(0, prospective_lines - existing_lines)
            except Exception as err:
                sys.stderr.write(f"UI Gate delta calculation notice: {err}\n")
        if line_delta <= 30:
            if is_hook_payload:
                print(json.dumps({"decision": "allow"}))
            sys.exit(0)

    # For new files or delta > 30, enforce design/mockup presence
    if has_mockup_or_design(target_file, extra_paths):
        if is_hook_payload:
            print(json.dumps({"decision": "allow"}))
        sys.exit(0)

    error_msg = "ERROR: UI Gate - Mockup or design document required before modifying frontend (delta > 30 lines or new file)"
    if is_hook_payload:
        print(json.dumps({
            "decision": "deny",
            "reason": error_msg
        }))
        sys.stderr.write(f"{error_msg}\n")
        sys.exit(0)
    else:
        print(error_msg)
        sys.exit(2)


if __name__ == "__main__":
    main()
