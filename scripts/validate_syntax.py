#!/usr/bin/env python3
"""
Generic Syntax Validator & Auto-Healing Hook (2026 Edition)
Validates syntax post-edit for Ruby, Python, JavaScript/Node, JSON, and Shell scripts.
If syntax validation fails, triggers auto_heal.py to match against known error patterns.

Usage:
  # CLI mode:
  python3 validate_syntax.py <file1> <file2> ...

  # PostToolUse Hook mode:
  python3 validate_syntax.py --hook
"""

import sys
import os
import json
import subprocess
import shutil
from pathlib import Path

AUTO_HEAL_SCRIPT = Path(__file__).resolve().parent / "auto_heal.py"


def find_target_file(payload: dict) -> str | None:
    try:
        import payload_utils
        res = payload_utils.find_target_file(payload)
        if res:
            return res
    except Exception as err:
        sys.stderr.write(f"payload_utils notice: {err}\n")
    # 1. Direct toolCall args
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    args = tool_call.get("args") or payload.get("args") or {}
    target = (
        args.get("TargetFile") or args.get("target_file") or args.get("targetFile") or
        args.get("filePath") or args.get("file_path") or args.get("Path") or args.get("path")
    )
    if target:
        return target

    # 2. Top-level keys
    for k in ("TargetFile", "target_file", "targetFile", "filePath", "file_path", "Path", "path"):
        if k in payload and isinstance(payload[k], str):
            return payload[k]

    # 3. Recursive search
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


def validate_typescript_fallback(filepath: Path) -> tuple[bool, str]:
    try:
        content = filepath.read_text(encoding="utf-8", errors="ignore")
    except Exception as e:
        return False, f"Failed to read file: {e}"

    stack = []
    pairs = {')': '(', '}': '{', ']': '['}
    in_single_quote = False
    in_double_quote = False
    in_backtick = False
    in_line_comment = False
    in_block_comment = False
    i = 0
    line_no = 1
    col_no = 1

    while i < len(content):
        ch = content[i]
        next_ch = content[i + 1] if i + 1 < len(content) else ""

        if ch == "\n":
            line_no += 1
            col_no = 0
            in_line_comment = False
            i += 1
            continue

        if in_line_comment:
            i += 1
            continue

        if in_block_comment:
            if ch == "*" and next_ch == "/":
                in_block_comment = False
                i += 2
                continue
            i += 1
            continue

        if ch == "/" and next_ch == "/" and not (in_single_quote or in_double_quote or in_backtick):
            in_line_comment = True
            i += 2
            continue

        if ch == "/" and next_ch == "*" and not (in_single_quote or in_double_quote or in_backtick):
            in_block_comment = True
            i += 2
            continue

        if ch == "\\" and (in_single_quote or in_double_quote or in_backtick):
            i += 2
            continue

        if ch == "'" and not (in_double_quote or in_backtick):
            in_single_quote = not in_single_quote
            i += 1
            continue

        if ch == '"' and not (in_single_quote or in_backtick):
            in_double_quote = not in_double_quote
            i += 1
            continue

        if ch == '`' and not (in_single_quote or in_double_quote):
            in_backtick = not in_backtick
            i += 1
            continue

        if not (in_single_quote or in_double_quote or in_backtick):
            if ch in "({[":
                stack.append((ch, line_no, col_no))
            elif ch in ")}]":
                expected = pairs[ch]
                if not stack:
                    return False, f"Unmatched closing '{ch}' at line {line_no}, col {col_no}"
                open_ch, o_line, o_col = stack.pop()
                if open_ch != expected:
                    return False, f"Mismatched bracket: expected '{ch}' matching '{open_ch}' from line {o_line}, col {o_col}"

        i += 1
        col_no += 1

    if in_single_quote or in_double_quote or in_backtick:
        return False, "Unclosed string literal in TypeScript file"
    if in_block_comment:
        return False, "Unclosed block comment in TypeScript file"
    if stack:
        open_ch, o_line, o_col = stack[-1]
        return False, f"Unclosed '{open_ch}' opened at line {o_line}, col {o_col}"

    return True, ""


def validate_file(filepath: Path) -> tuple[bool, str]:
    if not filepath.is_file():
        return True, ""

    ext = filepath.suffix.lower()

    try:
        # Python
        if ext == ".py":
            res = subprocess.run(
                [sys.executable, "-m", "py_compile", str(filepath)],
                capture_output=True,
                text=True,
                timeout=10
            )
            if res.returncode != 0:
                err = res.stderr.strip() or res.stdout.strip()
                return False, f"Python SyntaxError in {filepath.name}:\n{err}"

        # Ruby
        elif ext in (".rb", ".rake", ".gemspec"):
            res = subprocess.run(
                ["ruby", "-c", str(filepath)],
                capture_output=True,
                text=True,
                timeout=10
            )
            if res.returncode != 0:
                err = res.stderr.strip() or res.stdout.strip()
                return False, f"Ruby SyntaxError in {filepath.name}:\n{err}"

        # JavaScript / Node
        elif ext in (".js", ".mjs", ".cjs"):
            res = subprocess.run(
                ["node", "--check", str(filepath)],
                capture_output=True,
                text=True,
                timeout=10
            )
            if res.returncode != 0:
                err = res.stderr.strip() or res.stdout.strip()
                return False, f"JavaScript SyntaxError in {filepath.name}:\n{err}"

        # TypeScript / TSX
        elif ext in (".ts", ".tsx"):
            bun_bin = shutil.which("bun") or str(Path.home() / ".bun/bin/bun")
            if os.path.isfile(bun_bin):
                res = subprocess.run(
                    [bun_bin, "build", "--no-bundle", str(filepath)],
                    capture_output=True,
                    text=True,
                    timeout=10
                )
                if res.returncode != 0:
                    err = res.stderr.strip() or res.stdout.strip()
                    return False, f"TypeScript SyntaxError in {filepath.name}:\n{err}"
            else:
                ok, err = validate_typescript_fallback(filepath)
                if not ok:
                    return False, f"TypeScript SyntaxError in {filepath.name}:\n{err}"

        # JSON
        elif ext == ".json":
            content = filepath.read_text(encoding="utf-8", errors="ignore")
            try:
                json.loads(content)
            except Exception as e:
                return False, f"JSON SyntaxError in {filepath.name}:\n{e}"

        # Go
        elif ext == ".go":
            if shutil.which("gofmt"):
                res = subprocess.run(
                    ["gofmt", "-e", str(filepath)],
                    capture_output=True,
                    text=True,
                    timeout=10
                )
                if res.returncode != 0:
                    err = res.stderr.strip() or res.stdout.strip()
                    return False, f"Go SyntaxError in {filepath.name}:\n{err}"

        # PHP
        elif ext == ".php":
            if shutil.which("php"):
                res = subprocess.run(
                    ["php", "-l", str(filepath)],
                    capture_output=True,
                    text=True,
                    timeout=10
                )
                if res.returncode != 0:
                    err = res.stderr.strip() or res.stdout.strip()
                    return False, f"PHP SyntaxError in {filepath.name}:\n{err}"

        # Shell
        elif ext in (".sh", ".bash"):
            res = subprocess.run(
                ["bash", "-n", str(filepath)],
                capture_output=True,
                text=True,
                timeout=10
            )
            if res.returncode != 0:
                err = res.stderr.strip() or res.stdout.strip()
                return False, f"Shell SyntaxError in {filepath.name}:\n{err}"

    except Exception as e:
        return False, f"Validation exception for {filepath.name}: {e}"

    return True, ""


def trigger_auto_heal(error_msg: str) -> str:
    if not AUTO_HEAL_SCRIPT.exists():
        return ""
    try:
        cmd = [sys.executable, str(AUTO_HEAL_SCRIPT), "match", "--stdin"]
        res = subprocess.run(
            cmd,
            input=error_msg,
            text=True,
            capture_output=True,
            timeout=10
        )
        output = res.stdout.strip() or res.stderr.strip()
        return output
    except Exception as e:
        return f"Auto-heal execution failed: {e}"


def handle_hook_mode():
    if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
        sys.exit(0)
    raw = ""
    try:
        if not sys.stdin.isatty():
            raw = sys.stdin.read()
    except Exception as err:
        sys.stderr.write(f"Read notice: {err}\n")

    target_file = None
    if raw.strip():
        try:
            payload = json.loads(raw)
            target_file = find_target_file(payload)
        except Exception as err:
            sys.stderr.write(f"JSON notice: {err}\n")

    if not target_file:
        print(json.dumps({}))
        sys.exit(0)

    p = Path(target_file)
    ok, err_msg = validate_file(p)

    if not ok:
        auto_heal_output = trigger_auto_heal(err_msg)
        sys.stderr.write(f"\n❌ [PostToolUse] Syntax check failed for {p.name}:\n{err_msg}\n")
        if auto_heal_output:
            sys.stderr.write(f"\n{auto_heal_output}\n")
        print(json.dumps({}))
        sys.exit(1)

    print(json.dumps({}))
    sys.exit(0)


def handle_cli_mode():
    files = [f for f in sys.argv[1:] if not f.startswith("--")]
    if not files:
        print("Usage: python3 validate_syntax.py [--hook] <files...>")
        sys.exit(0)

    has_error = False
    for f in files:
        p = Path(f)
        ok, err_msg = validate_file(p)
        if not ok:
            has_error = True
            print(f"❌ {p}: FAIL")
            print(err_msg)
            auto_heal_output = trigger_auto_heal(err_msg)
            if auto_heal_output:
                print(auto_heal_output)
        else:
            print(f"✅ {p}: OK")

    sys.exit(1 if has_error else 0)


if __name__ == "__main__":
    if "--hook" in sys.argv or (not sys.stdin.isatty() and len(sys.argv) == 1):
        handle_hook_mode()
    else:
        handle_cli_mode()
