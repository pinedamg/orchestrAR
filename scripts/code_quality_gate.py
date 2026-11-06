#!/usr/bin/env python3
"""Code Quality Gate - PreToolUse Hook: methods <=25, catch-all blocker, diff <=150, telemetry day-1."""
import sys, os, json, re, ast, difflib
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

try:
    from code_quality_rules import check_recipe_pipeline, check_magic_literals
except ImportError:
    from scripts.code_quality_rules import check_recipe_pipeline, check_magic_literals

CODE_EXTENSIONS = {
    ".py", ".rb", ".rake", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs",
    ".dart", ".go", ".rs", ".java", ".c", ".cpp", ".cs", ".php", ".vue", ".svelte"
}

def check_diff_size(existing_content: str, prospective_content: str) -> list[str]:
    e_lines, p_lines = existing_content.splitlines(), prospective_content.splitlines()
    diff = list(difflib.unified_diff(e_lines, p_lines, lineterm=""))
    added = sum(1 for l in diff if l.startswith("+") and not l.startswith("+++"))
    removed = sum(1 for l in diff if l.startswith("-") and not l.startswith("---"))
    delta = max(added, removed, abs(len(p_lines) - len(e_lines)))
    return [f"Large diff detected ({delta} lines > 150 limit)."] if delta > 150 else []


def check_catch_all_js_dart(content: str) -> list[str]:
    violations = []
    for m in re.finditer(r'\bcatch\s*(?:\([^)]*\))?\s*\{\s*\}', content):
        line = content[:m.start()].count("\n") + 1
        violations.append(f"Empty catch block '{m.group(0).strip()}' at line {line}")
    return violations


def check_catch_all_python(content: str) -> list[str]:
    violations, lines = [], content.splitlines()
    pat = re.compile(r'^(\s*)except(?:\s+(?:Exception|BaseException|\([^)]*\b(?:Exception|BaseException)\b[^)]*\))(?:\s+as\s+[a-zA-Z0-9_]+)?)?\s*:(.*)$')
    i = 0
    while i < len(lines):
        m = pat.match(lines[i])
        if m:
            indent, inline = len(m.group(1)), m.group(2).split('#')[0].strip()
            block, j = [inline] if inline else [], i + 1
            while j < len(lines):
                stripped = lines[j].split('#')[0].strip()
                if stripped:
                    if len(lines[j]) - len(lines[j].lstrip()) <= indent:
                        break
                    block.append(stripped)
                j += 1
            body = " ".join(block)
            allowed = re.search(r'\b(raise|log|print|return|sys\.stderr|exit|continue|break)\b', body, re.IGNORECASE)
            if not allowed:
                violations.append(f"Python empty catch-all 'except' at line {i+1} without 'raise' or 'log'")
            i = j
        else:
            i += 1
    return violations


def check_catch_all_ruby(lines: list[str]) -> list[str]:
    violations = []
    rescue_pat = re.compile(r'^\s*rescue\s+(?:Exception(?:\s*=>\s*[a-zA-Z0-9_]+)?|=>\s*[a-zA-Z0-9_]+)\b(.*)$')
    end_pat = re.compile(r'^\s*(?:rescue\b|ensure\b|else\b|end\b)')
    i = 0
    while i < len(lines):
        m = rescue_pat.match(lines[i].split('#')[0])
        if m:
            inline = m.group(1).strip()
            block, j = [inline] if inline else [], i + 1
            while j < len(lines):
                clean = lines[j].split('#')[0].strip()
                if clean:
                    if end_pat.match(lines[j].split('#')[0]):
                        break
                    block.append(clean)
                j += 1
            body = " ".join(block)
            if not (re.search(r'\braise\b', body) or re.search(r'\blog', body, re.IGNORECASE)):
                violations.append(f"Ruby empty catch-all 'rescue' at line {i+1} without 'raise' or 'log'")
            i = j
        else:
            i += 1
    return violations


def check_methods_python(content: str) -> list[str]:
    warnings = []
    try:
        tree = ast.parse(content)
        for node in ast.walk(tree):
            if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
                end = getattr(node, "end_lineno", None)
                if end and (end - node.lineno + 1 > 25):
                    warnings.append(f"Method '{node.name}' exceeds 25 lines ({end - node.lineno + 1} lines)")
    except Exception as err:
        sys.stderr.write(f"ast.parse notice: {err}\n")
    return warnings


def check_methods_ruby(lines: list[str]) -> list[str]:
    warnings, open_methods, level = [], [], 0
    b_start = re.compile(r'^\s*(?:class|module|if|unless|case|while|until|for|begin)\b|\bdo(?:\s*\|[^|]*\|)?\s*$')
    d_start = re.compile(r'^\s*def\s+([a-zA-Z0-9_!?.]+)')
    e_pat = re.compile(r'^\s*end\b')
    for i, line in enumerate(lines, 1):
        clean = line.split('#')[0].strip()
        if not clean:
            continue
        dm = d_start.match(clean)
        if dm:
            open_methods.append((dm.group(1), i, level))
            level += 1
        elif b_start.search(clean):
            level += 1
        elif e_pat.search(clean):
            level -= 1
            if open_methods and level == open_methods[-1][2]:
                name, start, _ = open_methods.pop()
                if i - start + 1 > 25:
                    warnings.append(f"Method '{name}' exceeds 25 lines ({i - start + 1} lines)")
    return warnings


def check_methods_braces(lines: list[str]) -> list[str]:
    warnings, open_fns, depth = [], [], 0
    fn_pat = re.compile(
        r'(?:(?:async\s+)?function\s*([a-zA-Z0-9_$]+)?|'
        r'(?:const|let|var)\s+([a-zA-Z0-9_$]+)\s*=\s*(?:async\s*)?\([^)]*\)\s*=>|'
        r'^\s*(?:public|private|protected|static|async|\s)*(?:[a-zA-Z0-9_$<>,\[\]]+\s+)+([a-zA-Z0-9_$]+)\s*\([^)]*\)\s*(?:async\s*)?\{|'
        r'^\s*([a-zA-Z0-9_$]+)\s*\([^)]*\)\s*(?:async\s*)?\{)'
    )
    # Strip block comments /* ... */ before counting braces (preserving line indices)
    joined = "\n".join(lines)
    stripped = re.sub(r'/\*.*?\*/', lambda m: "\n" * m.group(0).count("\n"), joined, flags=re.DOTALL)
    cleaned_lines = stripped.split("\n")

    for i, line in enumerate(cleaned_lines, 1):
        clean = line.split('//')[0]
        no_str = re.sub(r'([\'"`]).*?\1', '', clean)
        m = fn_pat.search(clean)
        if m:
            open_fns.append((next((g for g in m.groups() if g), "anonymous"), i, depth))
        depth += no_str.count('{') - no_str.count('}')
        while open_fns and depth <= open_fns[-1][2]:
            name, start, _ = open_fns.pop()
            if i - start + 1 > 25:
                warnings.append(f"Function '{name}' exceeds 25 lines ({i - start + 1} lines)")
    return warnings


def check_catch_all_go(content: str) -> list[str]:
    violations = []
    for m in re.finditer(r'if\s+err\s*!=\s*nil\s*\{\s*\}', content):
        line = content[:m.start()].count("\n") + 1
        violations.append(f"Empty Go error block '{m.group(0).strip()}' at line {line}")
    return violations


def check_telemetry(filepath: str, content: str) -> list[str]:
    norm = filepath.replace("\\", "/").lower()
    if not any(p in norm for p in ("controller", "route", "endpoint", "api/")) or "test" in norm:
        return []
    if not re.search(r'\b(logger|logging|log)\.(info|warn|error|debug)\b|slog\.(Info|Warn|Error|Debug)|zap\b|Log::(info|warning|error|debug)', content, re.IGNORECASE):
        return ["Telemetry Day-1 Notice: Endpoint/controller file lacks structured logging (logger.info/error)."]
    return []


def analyze_code(filepath: str, existing_content: str, prospective_content: str, strict_magic_literals: bool = False) -> tuple[list[str], list[str]]:
    violations, warnings = [], []
    ext = Path(filepath).suffix.lower()
    if ext not in CODE_EXTENSIONS:
        return violations, warnings

    warnings.extend(check_diff_size(existing_content, prospective_content))
    warnings.extend(check_telemetry(filepath, prospective_content))

    recipe_violations = check_recipe_pipeline(filepath, prospective_content)
    violations.extend(recipe_violations)

    literal_findings = check_magic_literals(filepath, prospective_content)
    if strict_magic_literals or os.environ.get("MAGIC_LITERALS_AS_VIOLATION", "").lower() in ("1", "true") or os.environ.get("MAGIC_LITERALS_STRICT", "").lower() in ("1", "true"):
        violations.extend(literal_findings)
    else:
        warnings.extend(literal_findings)

    lines = prospective_content.splitlines()

    if ext == ".py":
        violations.extend(check_catch_all_python(prospective_content))
        warnings.extend(check_methods_python(prospective_content))
    elif ext in {".rb", ".rake"}:
        violations.extend(check_catch_all_ruby(lines))
        warnings.extend(check_methods_ruby(lines))
    elif ext in {".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".dart", ".php"}:
        violations.extend(check_catch_all_js_dart(prospective_content))
        warnings.extend(check_methods_braces(lines))
    elif ext == ".go":
        violations.extend(check_catch_all_go(prospective_content))
        warnings.extend(check_methods_braces(lines))
    else:
        warnings.extend(check_methods_braces(lines))

    return violations, warnings


def handle_hook():
    if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
        sys.exit(0)
    try:
        payload = json.load(sys.stdin)
    except Exception as err:
        sys.stderr.write(f"Hook stdin read notice: {err}\n")
        print(json.dumps({"decision": "allow"}))
        return

    call = payload.get("toolCall") or payload.get("tool_call") or {}
    name = call.get("name") or payload.get("tool_name", "")
    args = call.get("args") or payload.get("args", {})
    target = (
        args.get("TargetFile") or args.get("target_file") or args.get("targetFile") or
        args.get("filePath") or args.get("file_path") or args.get("Path") or args.get("path") or
        payload.get("TargetFile") or payload.get("Path") or ""
    )

    if not target:
        print(json.dumps({"decision": "allow"}))
        return

    path = Path(target)
    existing = ""
    if path.is_file():
        try:
            existing = path.read_text(errors="ignore")
        except Exception as err:
            sys.stderr.write(f"Read existing target notice: {err}\n")
            existing = ""
    if name in ("write_to_file", "write_file"):
        code = args.get("CodeContent") or args.get("Content") or args.get("content") or ""
        prospective = (existing + "\n" + code) if args.get("Append", False) else code
    elif name in ("replace_file_content", "edit_file"):
        t = args.get("TargetContent") or args.get("Target") or args.get("target") or ""
        r = args.get("ReplacementContent") or args.get("Replacement") or args.get("replacement") or ""
        prospective = existing.replace(t, r, 1) if t in existing else (existing + "\n" + r)
    else:
        prospective = existing

    violations, warnings = analyze_code(target, existing, prospective)
    if violations:
        label = "Empty catch-all" if any("catch-all" in v.lower() or "empty" in v.lower() for v in violations) else "Quality violation"
        reason = f"🛡️ CODE QUALITY GATE: {label} blocked: {'; '.join(violations)}"
        sys.stderr.write(f"{reason}\n")
        print(json.dumps({"decision": "deny", "reason": reason}))
        return

    for w in warnings:
        sys.stderr.write(f"⚠️ CODE QUALITY WARNING: {w}\n")
    print(json.dumps({"decision": "allow"}))


def main():
    if "--hook" in sys.argv or (not sys.stdin.isatty() and len(sys.argv) == 1):
        handle_hook()
        return
    files = [a for a in sys.argv[1:] if not a.startswith("-")]
    if not files:
        print("Usage: code_quality_gate.py [--hook] <files...>")
        sys.exit(0)
    exit_code = 0
    for f in files:
        if not Path(f).is_file():
            continue
        v, w = analyze_code(f, Path(f).read_text(errors="ignore"), Path(f).read_text(errors="ignore"))
        for err in v:
            print(f"❌ {f}: {err}")
            exit_code = 2
        for warn in w:
            print(f"⚠️ {f}: {warn}")
    sys.exit(exit_code)

if __name__ == "__main__":
    main()
