#!/usr/bin/env python3
"""Shared Payload & Tool Argument Extraction Utilities (2026 Edition)"""
import os
import sys
from pathlib import Path


def is_sensitive_path(filepath: str) -> bool:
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


def extract_arg(d: dict, *keys, default=None):
    if not isinstance(d, dict):
        return default
    for k in keys:
        if k in d and d[k] is not None:
            return d[k]
    return default


def get_tool_call_info(payload: dict) -> tuple[str, dict]:
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    tool_name = tool_call.get("name") or payload.get("tool_name") or payload.get("name") or ""
    args = tool_call.get("args") or payload.get("args") or payload
    return tool_name, args


def find_target_file(payload: dict) -> str | None:
    tool_name, args = get_tool_call_info(payload)
    target = (
        extract_arg(args, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path") or
        extract_arg(payload, "TargetFile", "targetFile", "target_file", "filePath", "file_path", "Path", "path")
    )
    if target:
        return str(target)

    def search_dict(d: dict) -> str | None:
        for k, v in d.items():
            if k.lower() in ("targetfile", "filepath") and isinstance(v, str):
                return v
            if isinstance(v, dict):
                res = search_dict(v)
                if res:
                    return res
        return None

    return search_dict(payload)


def get_file_contents(tool_name: str, args: dict, payload: dict | None = None) -> tuple[str, str, str, int]:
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
            # If target is not matched, calculate line delta instead of appending entire replacement
            target_lines = len(target.splitlines()) if target else 0
            repl_lines = len(replacement.splitlines()) if replacement else 0
            delta = max(0, repl_lines - target_lines)
            prospective_content = existing_content + ("\n" * delta)

    return target_file, existing_content, prospective_content, existing_lines
