#!/usr/bin/env python3
"""
Anti-God-File Gate & Code Health Analyzer (2026 Enterprise Edition)
Enforces Single Responsibility, modular design, exception sanitization, and prevents runaway file bloat.
CLI: python3 check_god_files.py <files...> | python3 check_god_files.py --git
Hook: reads tool JSON payload via stdin.
"""

import os
import sys
import json
import re
import subprocess
from pathlib import Path

# --- THRESHOLDS ---
NEW_FILE_SOFT_LIMIT, NEW_FILE_HARD_LIMIT = 250, 400
LEGACY_FILE_HARD_LIMIT, LEGACY_MAX_ALLOWED_DELTA = 600, 30
MAX_METHODS, MAX_CLASSES, MAX_REACT_HOOKS = 15, 2, 8

FRONTEND_EXTENSIONS = {".tsx", ".jsx", ".vue", ".svelte", ".dart"}
BACKEND_EXTENSIONS = {".py", ".rb", ".go", ".rs", ".java", ".c", ".cpp", ".cs"}
CODE_EXTENSIONS = FRONTEND_EXTENSIONS | BACKEND_EXTENSIONS | {".ts", ".js"}
IGNORE_PATHS = ("/dist/", "/build/", "/node_modules/", "/.git/", "/.next/", "/vendor/", "/poc/", "/db/schema.rb", "/db/migrate/", ".min.", ".bundle.", ".d.ts")

FN_PATTERNS = [
    r"^\s*(?:def|async\s+def)\s+([a-zA-Z0-9_]+)\s*\(",
    r"^\s*(?:public|private|protected|static|async|\s)*function\s+([a-zA-Z0-9_]+)\s*\(",
    r"^\s*(?:export\s+)?(?:const|let|var)\s+([a-zA-Z0-9_]+)\s*=\s*(?:async\s*)?\([^)]*\)\s*=>",
    r"^\s*(?:func)\s+(?:\([^)]+\)\s+)?([a-zA-Z0-9_]+)\s*\(",
    r"^\s*(?:pub\s+)?(?:async\s+)?fn\s+([a-zA-Z0-9_]+)\s*\(",
    r"^\s*(?:Widget|void|Future<[^>]+>|[A-Z][a-zA-Z0-9_]*)\s+([a-zA-Z0-9_]+)\s*\(",
]
CLASS_PATTERNS = [r"^\s*class\s+([a-zA-Z0-9_]+)", r"^\s*(?:export\s+)?class\s+([a-zA-Z0-9_]+)", r"^\s*struct\s+([a-zA-Z0-9_]+)"]
HOOK_PATTERNS = [r"\b(?:useState|useEffect|useMemo|useCallback|useRef|useContext|useQuery|useMutation)\s*\("]


def is_code_file(filepath: str) -> bool:
    path_str = str(filepath)
    if any(p in path_str for p in IGNORE_PATHS):
        return False
    return os.path.splitext(path_str)[1].lower() in CODE_EXTENSIONS


def count_symbols(lines: list, ext: str) -> tuple:
    c_cnt = sum(1 for line in lines if any(re.search(p, line) for p in CLASS_PATTERNS))
    m_cnt = sum(1 for line in lines if any(re.search(p, line) for p in FN_PATTERNS))
    h_cnt = sum(1 for line in lines if any(re.search(p, line) for p in HOOK_PATTERNS))
    return c_cnt, m_cnt, h_cnt


def check_exception_leakage(content: str, ext: str) -> list:
    leaks = []
    if ext == ".dart" and re.search(r'(?:SnackBar|showToast|Toast|Text)\s*\([^)]*(?:\$e\b|\${e\.toString\(\)})', content):
        leaks.append("Raw exception '$e' interpolation detected in UI/SnackBar. Use userFriendlyErrorMessage(e).")
    if ext in {".ts", ".tsx", ".js", ".jsx"} and re.search(r'toast\.(?:error|warning)\s*\(\s*(?:err|error)\.(?:message|stack)\s*\)', content):
        leaks.append("Raw exception message leaking into toast. Sanitize with user-safe message.")
    return leaks


def evaluate_content(content: str, filename: str = "", existing_lines: int = 0) -> dict:
    lines = content.splitlines()
    total_lines = len(lines)
    is_legacy = existing_lines >= NEW_FILE_HARD_LIMIT
    ext = os.path.splitext(filename)[1].lower() if filename else ""
    is_frontend = ext in FRONTEND_EXTENSIONS

    soft_limit = NEW_FILE_SOFT_LIMIT + (50 if is_frontend else 0)
    hard_limit = NEW_FILE_HARD_LIMIT + (50 if is_frontend else 0)

    class_count, method_count, hook_count = count_symbols(lines, ext)
    violations, warnings = [], []

    if is_legacy:
        delta = total_lines - existing_lines
        if delta > LEGACY_MAX_ALLOWED_DELTA:
            violations.append(f"Legacy file expansion rejected: +{delta} lines added (max allowed delta is +{LEGACY_MAX_ALLOWED_DELTA}). Extract new logic into a dedicated component/service rather than bloating legacy file.")
        elif total_lines > LEGACY_FILE_HARD_LIMIT:
            violations.append(f"Legacy file absolute limit breached ({total_lines} lines > {LEGACY_FILE_HARD_LIMIT}). Must refactor before adding lines.")
        else:
            warnings.append(f"Legacy file modified ({total_lines} lines). Keep edits minimal or extract submodules.")
    else:
        if total_lines > hard_limit:
            violations.append(f"Hard line limit exceeded: {total_lines} lines (max {hard_limit} for {ext or 'code'}). Split into smaller, cohesive modules.")
        elif total_lines > soft_limit:
            warnings.append(f"Soft line limit reached: {total_lines} lines (recommended < {soft_limit}).")

    is_test_file = bool(filename and ("test" in os.path.basename(filename).lower() or "/tests/" in filename.replace("\\", "/")))
    if class_count > MAX_CLASSES and not is_test_file:
        violations.append(f"Multiple classes declared ({class_count} classes). Violates Single Responsibility. Use one class per file.")
    if method_count > MAX_METHODS:
        warnings.append(f"High method density ({method_count} methods). Consider separating into helper services.")
    if hook_count > MAX_REACT_HOOKS:
        warnings.append(f"High React hook density ({hook_count} hooks). Extract complex state into custom hooks (e.g. use[Feature]State).")

    for leak in check_exception_leakage(content, ext):
        violations.append(f"Security/UX: {leak}")

    status = "REJECT" if violations else ("WARN" if warnings else "PASS")
    return {
        "file": filename, "total_lines": total_lines, "existing_lines": existing_lines,
        "is_legacy": is_legacy, "class_count": class_count, "method_count": method_count,
        "hook_count": hook_count, "violations": violations, "warnings": warnings, "status": status
    }


def handle_hook_mode():
    if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
        sys.exit(0)
    try:
        payload = json.load(sys.stdin)
    except Exception:
        print(json.dumps({"decision": "allow"}))
        return

    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    tool_name = tool_call.get("name") or payload.get("tool_name", "")
    args = tool_call.get("args") or payload.get("args", {})
    target_file = (
        args.get("TargetFile") or args.get("target_file") or args.get("targetFile") or
        args.get("filePath") or args.get("file_path") or args.get("Path") or args.get("path") or
        payload.get("TargetFile") or payload.get("Path") or ""
    )

    if not target_file or not is_code_file(target_file):
        print(json.dumps({"decision": "allow"}))
        return

    target_path = Path(target_file)
    existing_content, existing_lines = "", 0
    if target_path.exists():
        try:
            existing_content = target_path.read_text(errors="ignore")
            existing_lines = len(existing_content.splitlines())
        except Exception as err:
            sys.stderr.write(f"Error reading existing target: {err}\n")

    if tool_name in ("write_to_file", "write_file"):
        code = args.get("CodeContent") or args.get("Content") or args.get("content") or ""
        prospective = (existing_content + "\n" + code) if args.get("Append", False) else code
    elif tool_name in ("replace_file_content", "edit_file"):
        tgt = args.get("TargetContent") or args.get("Target") or args.get("target") or ""
        repl = args.get("ReplacementContent") or args.get("Replacement") or args.get("replacement") or ""
        prospective = existing_content.replace(tgt, repl, 1) if tgt in existing_content else existing_content + "\n" + repl
    else:
        print(json.dumps({"decision": "allow"}))
        return

    analysis = evaluate_content(prospective, target_file, existing_lines)
    if analysis["status"] == "REJECT":
        reasons = "; ".join(analysis["violations"])
        print(json.dumps({"decision": "deny", "reason": f"🛡️ ANTI-GOD-FILE GATE: Blocked edit on '{os.path.basename(target_file)}'. {reasons}"}))
        return

    print(json.dumps({"decision": "allow"}))


def handle_cli_mode():
    if "--git" in sys.argv:
        cmd = ["git", "diff", "--name-only", "--cached" if "--staged" in sys.argv else "HEAD"]
        try:
            res = subprocess.run(cmd, capture_output=True, text=True, check=True, timeout=10)
            files_to_check = [f.strip() for f in res.stdout.splitlines() if f.strip()]
        except Exception as e:
            print(f"Git diff error: {e}", file=sys.stderr)
            sys.exit(1)
    else:
        files_to_check = [arg for arg in sys.argv[1:] if not arg.startswith("--")]

    if not files_to_check:
        print("No files specified. Pass files or --git.")
        sys.exit(0)

    exit_code, results = 0, []
    for fpath in files_to_check:
        if not is_code_file(fpath):
            continue
        p = Path(fpath)
        if not p.is_file():
            continue
        try:
            content = p.read_text(errors="ignore")
            existing_lines = 0
            if "--git" in sys.argv:
                try:
                    head_res = subprocess.run(["git", "show", f"HEAD:{fpath}"], capture_output=True, text=True, timeout=10)
                    if head_res.returncode == 0:
                        existing_lines = len(head_res.stdout.splitlines())
                except Exception as err:
                    sys.stderr.write(f"git show fallback: {err}\n")
            res = evaluate_content(content, fpath, existing_lines)
            results.append(res)
            if res["status"] == "REJECT":
                exit_code = 2
            elif res["status"] == "WARN" and exit_code == 0:
                if "--strict" in sys.argv:
                    exit_code = 1
        except Exception as err:
            print(f"Error reading {fpath}: {err}", file=sys.stderr)

    if "--json" in sys.argv:
        print(json.dumps(results, indent=2))
        sys.exit(exit_code)

    print("=" * 60 + "\n 🛡️  ANTI-GOD-FILE CODE HEALTH REPORT (2026)\n" + "=" * 60)
    for r in results:
        icon = "✅" if r["status"] == "PASS" else ("⚠️" if r["status"] == "WARN" else "❌")
        tag = "[LEGACY]" if r["is_legacy"] else "[NEW/MODULAR]"
        print(f"\n{icon} [{r['status']}] {tag} {r['file']}\n   Lines: {r['total_lines']} | Classes: {r['class_count']} | Methods: {r['method_count']} | Hooks: {r['hook_count']}")
        for v in r["violations"]:
            print(f"   ⛔ {v}")
        for w in r["warnings"]:
            print(f"   ⚠️ {w}")

    print("\n" + "=" * 60)
    msg = {2: "RESULT: ❌ REJECTED (Modular health constraints violated).", 1: "RESULT: ⚠️ PASSED WITH WARNINGS.", 0: "RESULT: ✅ PASSED (Code within healthy boundaries)."}
    print(f"{msg.get(exit_code, '')}\n" + "=" * 60)
    sys.exit(exit_code)


if __name__ == "__main__":
    if "--hook" in sys.argv or (not sys.stdin.isatty() and len(sys.argv) == 1):
        handle_hook_mode()
    else:
        handle_cli_mode()
