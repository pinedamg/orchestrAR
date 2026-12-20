#!/usr/bin/env python3
"""Zero-token deterministic fast-path command gateway for orchestrAR (Law 3 & Law 7)."""

from __future__ import annotations

import re
import shlex
import shutil
import sqlite3
import subprocess
import sys
from pathlib import Path
from typing import Any

_REPO_ROOT = Path(__file__).resolve().parent.parent
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))

try:
    from scripts.command_safety_gate import classify_and_check_command
    from scripts.harness_state import HarnessStateManager
    from scripts.subagent_contracts import (
        ALLOWED_SPAWNS,
        L1_SCHEMAS,
        LEAF_SCHEMAS,
        MODEL_ROUTING_CONFIG,
        ROOT_ORCHESTRATOR_ROLE,
        RUNTIME_PROVISIONED_AGENTS,
    )
    from scripts.telemetry_manager import emit_telemetry
except ImportError:
    from command_safety_gate import classify_and_check_command
    from harness_state import HarnessStateManager
    from subagent_contracts import (
        ALLOWED_SPAWNS,
        L1_SCHEMAS,
        LEAF_SCHEMAS,
        MODEL_ROUTING_CONFIG,
        ROOT_ORCHESTRATOR_ROLE,
        RUNTIME_PROVISIONED_AGENTS,
    )
    from telemetry_manager import emit_telemetry

try:
    from orchestrar.core.heuristics_gateway import ZeroTokenGateway
except ImportError:
    ZeroTokenGateway = None  # type: ignore[assignment]

_TASK_KEY_RE = re.compile(r"^  ([a-zA-Z0-9_-]+):\s*(?:#.*)?$")
_TASK_DESC_RE = re.compile(r"^    desc:\s*(.+)$")


def _fast_path_result(matched: bool, rule: str, exit_code: int, output: str) -> dict[str, Any]:
    return {"matched": matched, "rule": rule, "exit_code": exit_code, "output": output, "tokens_used": 0}


def _format_role_line(role: str, tier: str) -> str:
    status = "provisioned" if role in RUNTIME_PROVISIONED_AGENTS else "fallback"
    cfg = MODEL_ROUTING_CONFIG.get(role, "inherit")
    model = cfg.get("default", "inherit") if isinstance(cfg, dict) else cfg
    spawns = sorted(ALLOWED_SPAWNS.get(role, ()))
    spawn_info = f", spawns={','.join(spawns)}" if spawns else ""
    return f"  - {role} [{tier}] ({status}, model={model}{spawn_info})"


def _format_agents_list() -> dict[str, Any]:
    """List root orchestrator, L1 domain leads, and L2 leaf workers."""
    l1_roles = sorted(set(L1_SCHEMAS.keys()) | {"product-lead"})
    l2_roles = sorted(LEAF_SCHEMAS.keys())
    lines = ["orchestrAR Agents:"]
    lines.append(_format_role_line(ROOT_ORCHESTRATOR_ROLE, "L0"))
    for role in l1_roles:
        lines.append(_format_role_line(role, "L1"))
    for role in l2_roles:
        lines.append(_format_role_line(role, "L2"))
    return _fast_path_result(True, "list_agents", 0, "\n".join(lines))


def _format_help() -> dict[str, Any]:
    """Return concise zero-token fast-path and CLI usage reference."""
    text = "\n".join(
        [
            "orchestrAR Fast-Path & CLI Reference (0 tokens):",
            "  list agents | agents   List L0/L1/L2 agent roles and routing",
            "  status | /status       Show SQLite WAL locks, spans, and gate metrics",
            "  task --list | tasks    List available Taskfile.yml tasks",
            "  help | ?               Show this command reference",
            "  !<cmd>                 Run safety-gated local command (shell=False)",
            "CLI flags: --status, --ticker, --once, --watch, --replay <id>, --session-id <id>, --db <path>, --json, --autonomous, --interactive",
        ]
    )
    return _fast_path_result(True, "help", 0, text)


def _format_status(db_path: Path | str | None = None) -> dict[str, Any]:
    """Read live SQLite WAL dashboard state and format locks, spans, and metrics."""
    target = Path(db_path) if db_path else None
    try:
        state = HarnessStateManager(target).get_live_dashboard_state()
    except (sqlite3.Error, OSError, ValueError):
        return _fast_path_result(True, "status", 1, "Unable to read harness status database safely.")
    locks = state.get("active_locks", {})
    spans = state.get("recent_spans", [])
    metrics = state.get("gate_metrics", {})
    lines = [
        f"Active locks: {len(locks)} | Recent spans: {len(spans)} | DB size: {state.get('db_size_bytes', 0)} bytes",
        f"Gate metrics: total={metrics.get('total', 0)} allowed={metrics.get('allowed', 0)} denied={metrics.get('denied', 0)}",
    ]
    for conv_id, info in list(locks.items())[:10]:
        lines.append(f"  LOCK {conv_id}: role={info.get('role', 'unknown')} status={info.get('status', 'active')}")
    for sp in spans[:10]:
        lines.append(f"  SPAN {sp.get('span_id', '')}: {sp.get('parent_role', '')} -> {sp.get('agent_role', '')} [{sp.get('status', '')}]")
    return _fast_path_result(True, "status", 0, "\n".join(lines))


def _format_doctor(db_path: Path | str | None = None) -> dict[str, Any]:
    """Run zero-token deterministic environment and SQLite WAL health diagnostics."""
    target = Path(db_path) if db_path else None
    db_info = "ok"
    try:
        state = HarnessStateManager(target).get_live_dashboard_state()
        db_info = f"ok ({state.get('db_size_bytes', 0)} bytes)"
    except (sqlite3.Error, OSError, ValueError):
        db_info = "unavailable"
    hooks_ready = (_REPO_ROOT / "hooks.json").exists() or (_REPO_ROOT / "hooks.json.template").exists()
    lines = [
        "orchestrAR Doctor (0 tokens):",
        f"  python: {sys.version.split()[0]}",
        f"  scripts_dir: {'ok' if (_REPO_ROOT / 'scripts').is_dir() else 'missing'}",
        f"  hooks_config: {'ok' if hooks_ready else 'missing'}",
        f"  harness_db: {db_info}",
    ]
    return _fast_path_result(True, "doctor", 0, "\n".join(lines))


def _format_plans() -> dict[str, Any]:
    """List markdown plan files under docs/plans with zero LLM tokens."""
    plans_dir = _REPO_ROOT / "docs" / "plans"
    if not plans_dir.is_dir():
        plans_dir = Path("docs/plans")
    plan_files = sorted(p.name for p in plans_dir.glob("*.md")) if plans_dir.is_dir() else []
    if not plan_files:
        return _fast_path_result(True, "plans", 0, "No plans found in docs/plans.")
    lines = ["Plans (docs/plans):"] + [f"  - docs/plans/{name}" for name in plan_files]
    return _fast_path_result(True, "plans", 0, "\n".join(lines))


def _parse_taskfile_tasks(taskfile_path: Path) -> list[tuple[str, str]]:
    """Parse top-level tasks and descriptions from Taskfile.yml using stdlib only."""
    if not taskfile_path.exists():
        return []
    tasks: list[tuple[str, str]] = []
    in_tasks = False
    current: str | None = None
    for line in taskfile_path.read_text(encoding="utf-8").splitlines():
        if line.strip() == "tasks:":
            in_tasks = True
            continue
        if in_tasks and line and not line.startswith(" ") and not line.startswith("#"):
            break
        if not in_tasks:
            continue
        key_match = _TASK_KEY_RE.match(line)
        if key_match:
            current = key_match.group(1)
            tasks.append((current, ""))
            continue
        desc_match = _TASK_DESC_RE.match(line)
        if desc_match and current and tasks:
            tasks[-1] = (current, desc_match.group(1).strip().strip("\"'"))
    return tasks


def _run_task_list() -> dict[str, Any]:
    """Run `task --list` via shutil.which or fall back to parsing Taskfile.yml."""
    task_bin = shutil.which("task")
    if task_bin:
        try:
            proc = subprocess.run([task_bin, "--list"], shell=False, capture_output=True, text=True, timeout=15)
            if proc.returncode == 0 and proc.stdout.strip():
                return _fast_path_result(True, "task_list", 0, proc.stdout.strip())
        except (OSError, subprocess.SubprocessError):
            emit_telemetry("fast_path.task_fallback", {"reason": "task_subprocess_error"}, status="warn")
    taskfile = _REPO_ROOT / "Taskfile.yml"
    if not taskfile.exists():
        taskfile = Path("Taskfile.yml")
    tasks = _parse_taskfile_tasks(taskfile)
    if not tasks:
        return _fast_path_result(True, "task_list", 0, "No tasks found in Taskfile.yml.")
    formatted = "\n".join(f"* {name}: {desc}" if desc else f"* {name}" for name, desc in tasks)
    return _fast_path_result(True, "task_list", 0, formatted)


def _run_bang_command(raw_cmd: str) -> dict[str, Any]:
    """Validate and execute !<cmd> with shell=False via command_safety_gate."""
    cmd = raw_cmd[1:].strip()
    if not cmd:
        return _fast_path_result(True, "bang_shell", 1, "Empty command after '!'.")
    _, safe, reason, _ = classify_and_check_command(cmd)
    if not safe:
        return _fast_path_result(True, "bang_shell", 1, reason or "Command blocked by safety gate.")
    try:
        args = shlex.split(cmd)
        if not args:
            return _fast_path_result(True, "bang_shell", 1, "Empty command after parsing.")
        proc = subprocess.run(args, shell=False, capture_output=True, text=True, timeout=30)
    except ValueError:
        return _fast_path_result(True, "bang_shell", 1, "Invalid command syntax.")
    except subprocess.TimeoutExpired:
        return _fast_path_result(True, "bang_shell", 1, "Command timed out.")
    except (OSError, subprocess.SubprocessError):
        return _fast_path_result(True, "bang_shell", 1, "Command execution failed.")
    chunks = [part.strip() for part in (proc.stdout, proc.stderr) if part and part.strip()]
    return _fast_path_result(True, "bang_shell", proc.returncode, "\n".join(chunks))


def _dispatch_rule(raw: str, db_path: Path | str | None) -> dict[str, Any]:
    """Match normalized prompt against zero-token deterministic rules."""
    lowered = raw.lower()
    if raw.startswith("!"):
        return _run_bang_command(raw)
    if lowered in {"list agents", "agents"}:
        return _format_agents_list()
    if lowered in {"help", "?"}:
        return _format_help()
    if ZeroTokenGateway is not None:
        gw_res = ZeroTokenGateway().evaluate(raw)
        if gw_res.bypass_llm:
            if gw_res.action == "run_doctor":
                return _format_doctor(db_path)
            if gw_res.action == "list_plans":
                return _format_plans()
            if gw_res.action == "show_status":
                return _format_status(db_path)
    if lowered in {"status", "/status"}:
        return _format_status(db_path)
    if lowered in {"task --list", "tasks"}:
        return _run_task_list()
    return _fast_path_result(False, "", 0, "")


def match_fast_path(user_input: str, db_path: Path | str | None = None) -> dict[str, Any]:
    """Evaluate user_input for 0-token deterministic execution before agentic routing."""
    raw = user_input.strip() if isinstance(user_input, str) else ""
    result = _dispatch_rule(raw, db_path) if raw else _fast_path_result(False, "", 0, "")
    status = "ok" if result["exit_code"] == 0 else "blocked"
    emit_telemetry(
        "fast_path.dispatch", {"rule": result["rule"], "matched": result["matched"], "exit_code": result["exit_code"]}, status=status
    )
    return result
