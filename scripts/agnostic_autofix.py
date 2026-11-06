#!/usr/bin/env python3
"""
Agnostic Auto-Fix Dispatcher (2026 Edition)
Detects the project's native formatter/linter by scanning the project root,
then runs auto-fix. If no formatter is found, passes through silently.

Usage:
  python3 agnostic_autofix.py <file>
  python3 agnostic_autofix.py --hook
"""

import sys
import os
import json
import subprocess
from pathlib import Path


def find_project_root(filepath):
    """Walk up from filepath to find project root."""
    filepath = filepath.resolve()
    curr = filepath.parent if filepath.is_file() else filepath
    while curr != curr.parent:
        if (curr / ".git").exists():
            return curr
        for marker in ("package.json", "Gemfile", "pyproject.toml", "pubspec.yaml",
                       "go.mod", "Cargo.toml", "build.gradle", "pom.xml"):
            if (curr / marker).exists():
                return curr
        curr = curr.parent
    return filepath.parent


def detect_and_fix(filepath):
    """Detect project stack and run the appropriate auto-fixer."""
    ext = filepath.suffix.lower()
    root = find_project_root(filepath)
    fixers = []

    # JavaScript / TypeScript
    if ext in (".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs"):
        pkg = root / "package.json"
        if pkg.exists():
            try:
                scripts = json.loads(pkg.read_text()).get("scripts", {})
                if "format" in scripts:
                    fixers.append(["npm", "run", "format", "--", str(filepath)])
                elif "lint:fix" in scripts:
                    fixers.append(["npm", "run", "lint:fix", "--", str(filepath)])
            except Exception as err:
                sys.stderr.write(f"package.json parse notice: {err}\n")
        if not fixers:
            if (root / ".prettierrc").exists() or (root / "prettier.config.js").exists():
                fixers.append(["npx", "--no-install", "prettier", "--write", str(filepath)])
            elif (root / ".eslintrc.json").exists() or (root / "eslint.config.js").exists():
                fixers.append(["npx", "--no-install", "eslint", "--fix", str(filepath)])

    # Python
    elif ext == ".py":
        if (root / "pyproject.toml").exists() or (root / "ruff.toml").exists():
            fixers.append(["ruff", "format", str(filepath)])
        elif (root / ".flake8").exists() or (root / "setup.cfg").exists():
            fixers.append(["autopep8", "--in-place", str(filepath)])

    # Ruby
    elif ext in (".rb", ".rake"):
        if (root / ".rubocop.yml").exists() or (root / "Gemfile").exists():
            fixers.append(["rubocop", "-A", "--fail-level", "error", str(filepath)])

    # Dart / Flutter
    elif ext == ".dart":
        fixers.append(["dart", "format", str(filepath)])

    # Go
    elif ext == ".go":
        fixers.append(["gofmt", "-w", str(filepath)])

    # PHP
    elif ext == ".php":
        import shutil
        pint_bin = root / "vendor/bin/pint"
        if pint_bin.exists():
            fixers.append([str(pint_bin), str(filepath)])
        elif shutil.which("php-cs-fixer"):
            fixers.append(["php-cs-fixer", "fix", str(filepath)])

    # Rust
    elif ext == ".rs":
        fixers.append(["rustfmt", str(filepath)])

    if not fixers:
        return True, "No formatter detected. Passing through."

    for cmd in fixers:
        try:
            res = subprocess.run(
                cmd, capture_output=True, text=True, timeout=30, cwd=str(root)
            )
            if res.returncode == 0:
                return True, f"Auto-fixed with: {' '.join(cmd[:2])}"
            else:
                return False, f"Auto-fix failed ({' '.join(cmd[:2])}): {res.stderr.strip()[:200]}"
        except FileNotFoundError:
            continue
        except Exception as e:
            return False, f"Auto-fix error: {e}"

    return True, "No available fixer succeeded. Passing through."


def find_target_file(payload):
    """Extract target file path from hook payload."""
    try:
        import payload_utils
        res = payload_utils.find_target_file(payload)
        if res:
            return res
    except Exception as err:
        sys.stderr.write(f"payload_utils notice: {err}\n")
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    args = tool_call.get("args") or payload.get("args") or {}
    target = (
        args.get("TargetFile") or args.get("target_file") or args.get("targetFile") or
        args.get("filePath") or args.get("file_path") or args.get("Path") or args.get("path")
    )
    if target:
        return target
    for k in ("TargetFile", "target_file", "targetFile", "filePath", "file_path", "Path", "path"):
        if k in payload and isinstance(payload[k], str):
            return payload[k]
    return None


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
    if not p.is_file():
        print(json.dumps({}))
        sys.exit(0)
    ok, msg = detect_and_fix(p)

    if ok:
        sys.stderr.write(f"[AutoFix] {msg}\n")
    else:
        sys.stderr.write(f"[AutoFix] {msg}\n")

    print(json.dumps({}))
    sys.exit(0)


def handle_cli_mode():
    files = [f for f in sys.argv[1:] if not f.startswith("--")]
    if not files:
        print("Usage: agnostic_autofix.py [--hook] <files...>")
        sys.exit(0)

    for f in files:
        p = Path(f)
        if not p.is_file():
            continue
        ok, msg = detect_and_fix(p)
        icon = "OK" if ok else "WARN"
        print(f"[{icon}] {f}: {msg}")


if __name__ == "__main__":
    if "--hook" in sys.argv or (not sys.stdin.isatty() and len(sys.argv) == 1):
        handle_hook_mode()
    else:
        handle_cli_mode()
