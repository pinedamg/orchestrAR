#!/usr/bin/env python3
"""SQLite WAL DDL schema, pattern seeding, dashboard query, and CLI helpers for HarnessStateManager."""

from __future__ import annotations

import argparse
import hashlib
import json
import sqlite3
import sys
from pathlib import Path
from typing import Any, Dict

SCHEMA_SQL = """
    CREATE TABLE IF NOT EXISTS sessions (session_id TEXT PRIMARY KEY, created_at REAL NOT NULL, status TEXT NOT NULL, metadata_json TEXT);
    CREATE TABLE IF NOT EXISTS checkpoints (checkpoint_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, step_index INTEGER NOT NULL, agent_role TEXT NOT NULL, state_json TEXT NOT NULL, created_at REAL NOT NULL, FOREIGN KEY (session_id) REFERENCES sessions (session_id));
    CREATE INDEX IF NOT EXISTS idx_checkpoints_session ON checkpoints (session_id, step_index);
    CREATE TABLE IF NOT EXISTS subagent_locks (conversation_id TEXT PRIMARY KEY, role TEXT NOT NULL, parent_id TEXT, status TEXT NOT NULL, timestamp REAL NOT NULL, expires_at REAL NOT NULL, metadata_json TEXT);
    CREATE INDEX IF NOT EXISTS idx_locks_expiry ON subagent_locks (expires_at);
    CREATE TABLE IF NOT EXISTS tool_invocations (invocation_id TEXT PRIMARY KEY, session_id TEXT, tool_name TEXT NOT NULL, args_hash TEXT, risk_tier TEXT NOT NULL, decision TEXT NOT NULL, created_at REAL NOT NULL);
    CREATE INDEX IF NOT EXISTS idx_tool_inv_session ON tool_invocations (session_id, tool_name, created_at);
    CREATE INDEX IF NOT EXISTS idx_tool_inv_breaker ON tool_invocations (session_id, tool_name, args_hash, created_at);
    CREATE TABLE IF NOT EXISTS hitl_approvals (token TEXT PRIMARY KEY, command_hash TEXT NOT NULL, approved_by TEXT NOT NULL DEFAULT 'user', approver TEXT NOT NULL DEFAULT 'operator-hitl', created_at REAL NOT NULL, expires_at REAL NOT NULL DEFAULT 0.0, consumed_at REAL);
    CREATE TABLE IF NOT EXISTS agent_spans (span_id TEXT PRIMARY KEY, session_id TEXT, parent_role TEXT, agent_role TEXT, status TEXT, prompt_preview TEXT, response_preview TEXT, est_tokens INTEGER, duration_ms REAL, started_at REAL, updated_at REAL);
    CREATE INDEX IF NOT EXISTS idx_spans_session ON agent_spans (session_id, started_at);
    CREATE TABLE IF NOT EXISTS error_patterns (id TEXT PRIMARY KEY, signature TEXT NOT NULL, project TEXT, root_cause TEXT, resolution TEXT, verified INTEGER, last_seen TEXT, pinned INTEGER);
    CREATE TABLE IF NOT EXISTS task_polls (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, caller_id TEXT NOT NULL, action TEXT NOT NULL, polled_at REAL NOT NULL);
    CREATE INDEX IF NOT EXISTS idx_task_polls ON task_polls (task_id, polled_at);
    CREATE TABLE IF NOT EXISTS grill_me_resolutions (resolution_id TEXT PRIMARY KEY, prompt_hash TEXT NOT NULL, session_id TEXT NOT NULL, ambiguity_score REAL NOT NULL, answers_json TEXT NOT NULL, resolved_by TEXT NOT NULL DEFAULT 'user', created_at REAL NOT NULL);
    CREATE INDEX IF NOT EXISTS idx_grill_me_prompt ON grill_me_resolutions (prompt_hash, created_at);
"""


def seed_error_patterns(conn: sqlite3.Connection) -> None:
    """Seed initial error_patterns from repository or home memory JSON if table is empty."""
    try:
        row = conn.execute("SELECT COUNT(*) FROM error_patterns;").fetchone()
        if row and row[0] > 0:
            return
        candidates = [
            Path(__file__).resolve().parent.parent / "memory" / "error_patterns.json",
            Path.cwd() / "memory" / "error_patterns.json",
            Path.home() / ".agents/memory/error_patterns.json",
        ]
        seed_file = next((p for p in candidates if p.is_file()), None)
        if not seed_file:
            return
        data = json.loads(seed_file.read_text(encoding="utf-8"))
        for it in data:
            conn.execute(
                "INSERT OR IGNORE INTO error_patterns VALUES (?, ?, ?, ?, ?, ?, ?, ?);",
                (
                    it.get("id"),
                    it.get("signature", ""),
                    it.get("project", "global"),
                    it.get("root_cause", ""),
                    it.get("resolution", ""),
                    1 if it.get("verified") else 0,
                    str(it.get("last_seen", "")),
                    1 if it.get("pinned") else 0,
                ),
            )
    except Exception as err:
        sys.stderr.write(f"[HarnessState] Error seeding error patterns: {err}\n")


def build_dashboard_state(conn: sqlite3.Connection, db_path: Path, active_locks: Dict[str, Any], now: float) -> Dict[str, Any]:
    """Assemble live dashboard telemetry dictionary from state SQLite connection."""
    spans = [dict(r) for r in conn.execute("SELECT * FROM agent_spans ORDER BY started_at DESC LIMIT 50;").fetchall()]
    tools = [dict(r) for r in conn.execute("SELECT * FROM tool_invocations ORDER BY created_at DESC LIMIT 50;").fetchall()]
    stats = conn.execute(
        "SELECT COUNT(*) as total, SUM(CASE WHEN decision = 'allow' THEN 1 ELSE 0 END) as allowed, "
        "SUM(CASE WHEN decision = 'deny' THEN 1 ELSE 0 END) as denied, "
        "SUM(CASE WHEN risk_tier = 'hitl' THEN 1 ELSE 0 END) as hitl_total FROM tool_invocations;"
    ).fetchone()
    patterns = [dict(r) for r in conn.execute("SELECT * FROM error_patterns ORDER BY pinned DESC, id ASC;").fetchall()]
    db_size = db_path.stat().st_size if db_path.exists() else 0
    allowed_c, denied_c = stats["allowed"] or 0, stats["denied"] or 0
    return {
        "active_locks": active_locks,
        "recent_spans": spans,
        "tool_invocations": tools,
        "gate_metrics": {
            "total": stats["total"] or 0,
            "allowed": allowed_c,
            "denied": denied_c,
            "hitl_total": stats["hitl_total"] or 0,
            "savings_tokens": denied_c * 850,
        },
        "db_size_bytes": db_size,
        "error_patterns": patterns,
        "timestamp": now,
    }


def _dispatch_cli(manager: Any, args: argparse.Namespace) -> None:
    if args.dream:
        print(f"Consolidation complete: {manager.consolidate_dream()} records pruned.")
    elif args.finalize_spans:
        closed, backfilled = manager.reconcile_agent_spans()
        print(f"Finalized {closed} stale agent spans, backfilled {backfilled} durations.")
    elif args.locks:
        print(json.dumps(manager.get_active_locks(), indent=2))
    elif args.clear_lock:
        print(f"Lock {args.clear_lock} cleared: {manager.clear_subagent_lock(args.clear_lock)}")
    elif args.approve_cmd:
        cmd_h = hashlib.sha256(args.approve_cmd.strip().encode("utf-8")).hexdigest()[:16]
        print(
            f"Granted HITL approval token '{manager.grant_hitl_approval(cmd_h, approved_by='user')}' for command: {args.approve_cmd.strip()}"
        )
    elif args.hitl_grant:
        arg = args.hitl_grant.strip()
        is_hex = len(arg) == 16 and all(c in "0123456789abcdefABCDEF" for c in arg)
        tok = (
            manager.grant_hitl_approval(arg, approved_by="hitl_grant")
            if is_hex
            else manager.grant_hitl_approval_by_session(arg, approved_by="hitl_grant")
        )
        print(f"Granted HITL approval token '{tok}' for target: {arg}")
    elif args.abort_subagent:
        manager.abort_subagent(args.abort_subagent)
        print(json.dumps({"status": "aborted", "conversation_id": args.abort_subagent}))
    elif args.kill_blocked:
        killed = manager.kill_blocked()
        print(json.dumps({"status": "killed", "killed_count": len(killed), "conversations": killed}))
    elif args.dashboard_state:
        print(json.dumps(manager.get_live_dashboard_state(), indent=2))


def run_cli(manager_cls: Any) -> None:
    """CLI entrypoint preserving all HarnessStateManager flags."""
    parser = argparse.ArgumentParser(description="Harness State Manager CLI")
    for flag, kw in (
        ("--dream", {"action": "store_true", "help": "Run dream memory consolidation"}),
        ("--finalize-spans", {"action": "store_true", "help": "Close agent spans stuck running past stale cutoff"}),
        ("--locks", {"action": "store_true", "help": "List active subagent locks"}),
        ("--clear-lock", {"type": str, "help": "Clear a specific lock by conversation_id"}),
        ("--approve-cmd", {"type": str, "help": "Grant explicit HITL approval token for a command string"}),
        ("--hitl-grant", {"type": str, "help": "Grant explicit single-use HITL approval token"}),
        ("--dashboard-state", {"action": "store_true", "help": "Dump live dashboard state as JSON"}),
        ("--abort-subagent", {"type": str, "help": "Abort a specific subagent"}),
        ("--kill-blocked", {"action": "store_true", "help": "Kill all hitl_blocked subagents"}),
    ):
        parser.add_argument(flag, **kw)
    args = parser.parse_args()
    if any(vars(args).values()):
        _dispatch_cli(manager_cls(), args)
    else:
        parser.print_help()
