#!/usr/bin/env python3
"""Anti-God-File Gate & Code Health Analyzer (2026 Enterprise Edition)."""

import json, os, re, subprocess, sys
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

try:
    from ast_strict_checks import check_python_ast_strict, is_strict_ast_active
except ImportError:
    from scripts.ast_strict_checks import check_python_ast_strict, is_strict_ast_active

# --- THRESHOLDS ---
NEW_FILE_SOFT_LIMIT, NEW_FILE_HARD_LIMIT = 250, 400
LEGACY_FILE_HARD_LIMIT, LEGACY_MAX_ALLOWED_DELTA = 600, 30
MAX_METHODS, MAX_CLASSES, MAX_REACT_HOOKS = 15, 2, 8

FRONTEND_EXTENSIONS = {".tsx", ".jsx", ".vue", ".svelte", ".dart"}
CODE_EXTENSIONS = FRONTEND_EXTENSIONS | {".py", ".rb", ".go", ".rs", ".java", ".c", ".cpp", ".cs", ".ts", ".js"}
IGNORE_PATHS = tuple("/dist/ /build/ /node_modules/ /.git/ /.next/ /vendor/ /poc/ /db/schema.rb /db/migrate/ .min. .bundle. .d.ts".split())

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
    if ext == ".dart" and re.search(r"(?:SnackBar|showToast|Toast|Text)\s*\([^)]*(?:\$e\b|\${e\.toString\(\)})", content):
        leaks.append("Raw exception '$e' interpolation detected in UI/SnackBar. Use userFriendlyErrorMessage(e).")
    if ext in {".ts", ".tsx", ".js", ".jsx"} and re.search(
        r"toast\.(?:error|warning)\s*\(\s*(?:err|error)\.(?:message|stack)\s*\)", content
    ):
        leaks.append("Raw exception message leaking into toast. Sanitize with user-safe message.")
    return leaks


def _check_line_limits(total_lines: int, existing_lines: int, ext: str, is_legacy: bool) -> tuple[list, list]:
    """Evaluate file line counts against legacy or new/modular budgets."""
    is_frontend = ext in FRONTEND_EXTENSIONS
    soft_limit = NEW_FILE_SOFT_LIMIT + (50 if is_frontend else 0)
    hard_limit = NEW_FILE_HARD_LIMIT + (50 if is_frontend else 0)
    violations, warnings = [], []
    if is_legacy:
        delta = total_lines - existing_lines
        if delta > LEGACY_MAX_ALLOWED_DELTA:
            violations.append(
                f"Legacy file expansion rejected: +{delta} lines added (max allowed delta is +{LEGACY_MAX_ALLOWED_DELTA}). Extract new logic into a dedicated component/service rather than bloating legacy file."
            )
        elif total_lines > LEGACY_FILE_HARD_LIMIT:
            violations.append(
                f"Legacy file absolute limit breached ({total_lines} lines > {LEGACY_FILE_HARD_LIMIT}). Must refactor before adding lines."
            )
        else:
            warnings.append(f"Legacy file modified ({total_lines} lines). Keep edits minimal or extract submodules.")
    elif total_lines > hard_limit:
        violations.append(
            f"Hard line limit exceeded: {total_lines} lines (max {hard_limit} for {ext or 'code'}). Split into smaller, cohesive modules."
        )
    elif total_lines > soft_limit:
        warnings.append(f"Soft line limit reached: {total_lines} lines (recommended < {soft_limit}).")
    return violations, warnings


def _check_strict_python_ast(content: str, filename: str, ext: str, existing_lines: int, is_new_file: bool | None = None) -> list:
    if ext != ".py" or not is_strict_ast_active(filename, existing_lines, is_new_file=is_new_file):
        return []
    return check_python_ast_strict(content)


def _check_symbol_limits(filename: str, class_count: int, method_count: int, hook_count: int) -> tuple[list, list]:
    violations, warnings = [], []
    is_test = bool(filename and ("test" in os.path.basename(filename).lower() or "/tests/" in filename.replace("\\", "/")))
    if class_count > MAX_CLASSES and not is_test:
        violations.append(f"Multiple classes declared ({class_count} classes). Violates Single Responsibility. Use one class per file.")
    if method_count > MAX_METHODS:
        warnings.append(f"High method density ({method_count} methods). Consider separating into helper services.")
    if hook_count > MAX_REACT_HOOKS:
        warnings.append(f"High React hook density ({hook_count} hooks). Extract complex state into custom hooks (e.g. use[Feature]State).")
    return violations, warnings


def evaluate_content(content: str, filename: str = "", existing_lines: int = 0, is_new_file: bool | None = None) -> dict:
    lines = content.splitlines()
    total_lines, is_legacy = len(lines), existing_lines >= NEW_FILE_HARD_LIMIT
    ext = os.path.splitext(filename)[1].lower() if filename else ""
    class_count, method_count, hook_count = count_symbols(lines, ext)
    violations, warnings = _check_line_limits(total_lines, existing_lines, ext, is_legacy)
    sym_v, sym_w = _check_symbol_limits(filename, class_count, method_count, hook_count)
    violations.extend(sym_v)
    warnings.extend(sym_w)
    violations.extend(f"Security/UX: {leak}" for leak in check_exception_leakage(content, ext))
    violations.extend(_check_strict_python_ast(content, filename, ext, existing_lines, is_new_file=is_new_file))
    status = "REJECT" if violations else ("WARN" if warnings else "PASS")
    return {
        "file": filename,
        "total_lines": total_lines,
        "existing_lines": existing_lines,
        "is_legacy": is_legacy,
        "class_count": class_count,
        "method_count": method_count,
        "hook_count": hook_count,
        "violations": violations,
        "warnings": warnings,
        "status": status,
        "reason": "; ".join(violations),
    }


def _extract_hook_target(payload: dict) -> tuple[str, dict, str]:
    tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
    tool_name = tool_call.get("name") or payload.get("tool_name", "")
    args = tool_call.get("args") or payload.get("args", {})
    keys = ("TargetFile", "target_file", "targetFile", "filePath", "file_path", "Path", "path")
    target_file = next((args.get(k) for k in keys if args.get(k)), None) or payload.get("TargetFile") or payload.get("Path") or ""
    return tool_name, args, target_file


def _compute_hook_prospective(tool_name: str, args: dict, existing: str) -> str | None:
    if tool_name in ("write_to_file", "write_file"):
        code = args.get("CodeContent") or args.get("Content") or args.get("content") or ""
        return (existing + "\n" + code) if args.get("Append", False) else code
    if tool_name in ("replace_file_content", "edit_file"):
        tgt = args.get("TargetContent") or args.get("Target") or args.get("target") or ""
        repl = args.get("ReplacementContent") or args.get("Replacement") or args.get("replacement") or ""
        return existing.replace(tgt, repl, 1) if tgt in existing else existing + "\n" + repl
    return None


def _read_existing_lines(target_file: str) -> tuple[str, int]:
    if not Path(target_file).exists():
        return "", 0
    try:
        text = Path(target_file).read_text(errors="ignore")
        return text, len(text.splitlines())
    except Exception as err:
        sys.stderr.write(f"Error reading existing target: {err}\n")
        return "", 0


def handle_hook_mode():
    if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
        sys.exit(0)
    try:
        payload = json.load(sys.stdin)
    except Exception as err:
        sys.stderr.write(f"Hook stdin read notice: {err}\n")
        print(json.dumps({"decision": "allow"}))
        return
    tool_name, args, target_file = _extract_hook_target(payload)
    if not target_file or not is_code_file(target_file):
        print(json.dumps({"decision": "allow"}))
        return
    existing_content, existing_lines = _read_existing_lines(target_file)
    is_new = (not Path(target_file).exists()) or (existing_lines == 0)
    prospective = _compute_hook_prospective(tool_name, args, existing_content)
    if prospective is None:
        print(json.dumps({"decision": "allow"}))
        return
    analysis = evaluate_content(prospective, target_file, existing_lines, is_new_file=is_new)
    if analysis["status"] == "REJECT":
        reason = f"🛡️ ANTI-GOD-FILE GATE: Blocked edit on '{os.path.basename(target_file)}'. {analysis['reason']}"
        print(json.dumps({"decision": "deny", "reason": reason}))
        return
    print(json.dumps({"decision": "allow"}))


def _resolve_cli_files() -> list[str]:
    if "--git" not in sys.argv:
        return [arg for arg in sys.argv[1:] if not arg.startswith("--")]
    cmd = ["git", "diff", "--name-only", "--cached" if "--staged" in sys.argv else "HEAD"]
    try:
        res = subprocess.run(cmd, capture_output=True, text=True, check=True, timeout=10)
        return [f.strip() for f in res.stdout.splitlines() if f.strip()]
    except Exception as e:
        print(f"Git diff error: {e}", file=sys.stderr)
        sys.exit(1)


def _evaluate_cli_file(fpath: str) -> dict | None:
    p = Path(fpath)
    if not is_code_file(fpath) or not p.is_file():
        return None
    content, existing_lines = p.read_text(errors="ignore"), 0
    strict_cli = ("--strict" in sys.argv) or (os.environ.get("STRICT_AST_GATES") == "1")
    is_new: bool | None = True if strict_cli else False
    if "--git" in sys.argv:
        try:
            head_res = subprocess.run(["git", "show", f"HEAD:{fpath}"], capture_output=True, text=True, timeout=10)
            if head_res.returncode == 0:
                existing_lines = len(head_res.stdout.splitlines())
            else:
                is_new = True
        except Exception as err:
            sys.stderr.write(f"git show fallback: {err}\n")
    return evaluate_content(content, fpath, existing_lines, is_new_file=is_new)


def _print_cli_report(results: list[dict], exit_code: int) -> None:
    print("=" * 60 + "\n 🛡️  ANTI-GOD-FILE CODE HEALTH REPORT (2026)\n" + "=" * 60)
    for r in results:
        icon = "✅" if r["status"] == "PASS" else ("⚠️" if r["status"] == "WARN" else "❌")
        tag = "[LEGACY]" if r["is_legacy"] else "[NEW/MODULAR]"
        print(
            f"\n{icon} [{r['status']}] {tag} {r['file']}\n   Lines: {r['total_lines']} | Classes: {r['class_count']} | Methods: {r['method_count']} | Hooks: {r['hook_count']}"
        )
        for v in r["violations"]:
            print(f"   ⛔ {v}")
        for w in r["warnings"]:
            print(f"   ⚠️ {w}")
    msg = {
        2: "RESULT: ❌ REJECTED (Modular health constraints violated).",
        1: "RESULT: ⚠️ PASSED WITH WARNINGS.",
        0: "RESULT: ✅ PASSED (Code within healthy boundaries).",
    }
    print("\n" + "=" * 60 + f"\n{msg.get(exit_code, '')}\n" + "=" * 60)


def handle_cli_mode():
    files_to_check = _resolve_cli_files()
    if not files_to_check:
        print("No files specified. Pass files or --git.")
        sys.exit(0)
    exit_code, results = 0, []
    for fpath in files_to_check:
        try:
            res = _evaluate_cli_file(fpath)
            if not res:
                continue
            results.append(res)
            if res["status"] == "REJECT":
                exit_code = 2
            elif res["status"] == "WARN" and exit_code == 0 and "--strict" in sys.argv:
                exit_code = 1
        except Exception as err:
            print(f"Error reading {fpath}: {err}", file=sys.stderr)
    if "--json" in sys.argv:
        print(json.dumps(results, indent=2))
        sys.exit(exit_code)
    _print_cli_report(results, exit_code)
    sys.exit(exit_code)


if __name__ == "__main__":
    if "--hook" in sys.argv or (not sys.stdin.isatty() and len(sys.argv) == 1):
        handle_hook_mode()
    else:
        handle_cli_mode()
