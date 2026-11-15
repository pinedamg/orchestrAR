#!/usr/bin/env python3
"""Shared incremental strict Python AST checks and PreToolUse TDD RED-Lock helpers."""

import ast
import json
import os
import sys
import time
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

EXEMPT_DIRS = frozenset({"tests", "test", "docs", "__tests__", "spec"})
RED_LOCK_WINDOW_SECONDS = 600.0
MAX_FUNCTION_LINES = 25


def is_strict_ast_active(
    filepath: str,
    existing_lines: int = 0,
    existing_content: str = "",
    is_new_file: bool | None = None,
) -> bool:
    """Return True when STRICT_AST_GATES=1 or the target file is newly created/empty."""
    if os.environ.get("STRICT_AST_GATES") == "1":
        return True
    if is_new_file is not None:
        return bool(is_new_file)
    if existing_lines != 0 or existing_content:
        return False
    if not filepath:
        return True
    p = Path(filepath)
    return (not p.exists()) or (p.stat().st_size == 0)


def _is_broad_exception(exc_type: ast.expr | None) -> bool:
    """Return True for Exception, BaseException, or tuples containing them."""
    if exc_type is None:
        return True
    if isinstance(exc_type, ast.Name):
        return exc_type.id in ("Exception", "BaseException")
    if isinstance(exc_type, ast.Tuple):
        return any(_is_broad_exception(elt) for elt in exc_type.elts)
    return False


def _is_silent_body(body: list[ast.stmt]) -> bool:
    """Return True if an except handler body only contains pass or constant/... expressions."""
    if not body:
        return True
    return all(isinstance(stmt, ast.Pass) or (isinstance(stmt, ast.Expr) and isinstance(stmt.value, ast.Constant)) for stmt in body)


def check_python_ast_strict(content: str) -> list[str]:
    """Return strict AST violations: >25L functions, bare except, and silent catch-alls."""
    violations: list[str] = []
    try:
        tree = ast.parse(content)
    except SyntaxError as err:
        sys.stderr.write(f"[ast_strict_checks] ast.parse notice: {err}\n")
        return violations
    for node in ast.walk(tree):
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            end = getattr(node, "end_lineno", None)
            if end and (end - node.lineno + 1) > MAX_FUNCTION_LINES:
                violations.append(f"Method '{node.name}' exceeds {MAX_FUNCTION_LINES} lines ({end - node.lineno + 1} lines)")
        elif isinstance(node, ast.ExceptHandler):
            if node.type is None:
                violations.append(f"Python bare 'except:' catch-all at line {node.lineno}")
            elif _is_broad_exception(node.type) and _is_silent_body(node.body):
                violations.append(f"Python silent catch-all 'except' at line {node.lineno} without 'raise' or 'log'")
    return violations


def is_production_code_path(filepath: str) -> bool:
    """Return True for scripts/*.py and src/* excluding tests, docs, and test/spec files."""
    if not filepath:
        return False
    norm = filepath.replace("\\", "/")
    parts = [p for p in norm.split("/") if p]
    if any(seg.lower() in EXEMPT_DIRS for seg in parts):
        return False
    base = os.path.basename(norm).lower()
    if base.startswith("test_") or base.endswith("_test.py") or ".spec." in base or ".test." in base:
        return False
    if "src" in parts:
        return True
    return "scripts" in parts and base.endswith(".py")


def _has_recent_test_invocation(conn, conv_id: str, cutoff: float) -> bool:
    """Return True if tool_invocations has a recent risk_tier='test' record."""
    if conv_id == "global":
        row = conn.execute(
            "SELECT COUNT(*) FROM tool_invocations WHERE risk_tier = 'test' AND created_at >= ?;",
            (cutoff,),
        ).fetchone()
    else:
        row = conn.execute(
            "SELECT COUNT(*) FROM tool_invocations WHERE session_id = ? AND risk_tier = 'test' AND created_at >= ?;",
            (conv_id, cutoff),
        ).fetchone()
    return bool(row and row[0] > 0)


def _has_recent_red_checkpoint(conn, conv_id: str, cutoff: float) -> bool:
    """Return True if checkpoints contain a recent RED tdd_state entry."""
    if conv_id == "global":
        rows = conn.execute(
            "SELECT state_json FROM checkpoints WHERE created_at >= ? ORDER BY created_at DESC LIMIT 10;",
            (cutoff,),
        ).fetchall()
    else:
        rows = conn.execute(
            "SELECT state_json FROM checkpoints WHERE session_id = ? AND created_at >= ? ORDER BY created_at DESC LIMIT 10;",
            (conv_id, cutoff),
        ).fetchall()
    for row in rows:
        try:
            data = json.loads(row[0] or "{}")
            if isinstance(data, dict) and str(data.get("tdd_state", "")).upper() == "RED":
                return True
        except ValueError as err:
            sys.stderr.write(f"[ast_strict_checks] checkpoint JSON notice: {err}\n")
    return False


def _has_recent_test_activity(conv_id: str) -> bool:
    """Check HarnessStateManager for recent risk_tier='test' invocation or RED checkpoint."""
    cutoff = time.time() - RED_LOCK_WINDOW_SECONDS
    try:
        try:
            from harness_state import HarnessStateManager
        except ImportError:
            from scripts.harness_state import HarnessStateManager
        conn = HarnessStateManager().get_connection()
        try:
            if _has_recent_test_invocation(conn, conv_id, cutoff):
                return True
            return _has_recent_red_checkpoint(conn, conv_id, cutoff)
        finally:
            conn.close()
    except Exception as err:
        sys.stderr.write(f"[ast_strict_checks] RED-Lock DB notice: {err}\n")
        return False


def check_tdd_red_lock(target_file: str, conv_id: str, strict_active: bool) -> dict | None:
    """Enforce PreToolUse TDD RED-Lock for strict production writes; return deny dict or None."""
    if not strict_active or os.environ.get("SKIP_TDD_RED_LOCK") == "1" or not is_production_code_path(target_file):
        return None
    session_id = str(conv_id or "global")
    if _has_recent_test_activity(session_id):
        return None
    return {
        "decision": "deny",
        "reason": (
            f"🛡️ TDD RED-LOCK GATE: Blocked write to '{os.path.basename(target_file)}' without a recent "
            "test execution (risk_tier='test') or RED checkpoint in the last 600s. Run tests first or set SKIP_TDD_RED_LOCK=1."
        ),
    }
