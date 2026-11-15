#!/usr/bin/env python3
"""Live visibility ticker & session event replay for orchestrAR (EPIC-1 Slice 1.4)."""

from __future__ import annotations

import argparse
import json
import os
import sqlite3
import sys
import time
from pathlib import Path
from typing import Any

DEFAULT_DB_PATH = Path.home() / ".agents" / "run" / "harness.db"
DEFAULT_TELEMETRY_DB = Path.home() / ".agents" / "run" / "harness_telemetry.db"


def _log_telemetry(event: str, status: str, **context: Any) -> None:
    sys.stderr.write(json.dumps({"event": event, "status": status, "context": context, "ts": time.time()}) + "\n")


def _open_db(path: Path) -> sqlite3.Connection | None:
    if not path.exists():
        return None
    try:
        conn = sqlite3.connect(str(path), timeout=5.0)
        conn.row_factory = sqlite3.Row
        return conn
    except sqlite3.Error as err:
        _log_telemetry("ticker_db_open", "error", db=path.name, error_type=type(err).__name__)
        return None


def _has_table(conn: sqlite3.Connection, table: str) -> bool:
    row = conn.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name=? LIMIT 1;", (table,)).fetchone()
    return row is not None


def _db_has_any_table(path: Path, tables: tuple[str, ...]) -> bool:
    conn = _open_db(path)
    if not conn:
        return False
    try:
        return any(_has_table(conn, tbl) for tbl in tables)
    except sqlite3.Error:
        return False
    finally:
        conn.close()


def _resolve_db_paths(db_path: Path | str | None = None, telemetry_db_path: Path | str | None = None) -> tuple[Path, Path]:
    env_state, env_tel = os.environ.get("HARNESS_STATE_DB"), os.environ.get("HARNESS_TELEMETRY_DB")
    state_db = Path(db_path) if db_path is not None else (Path(env_state) if env_state else DEFAULT_DB_PATH)
    if telemetry_db_path is not None:
        tel_db = Path(telemetry_db_path)
    elif env_tel:
        tel_db = Path(env_tel)
    elif db_path is not None and _db_has_any_table(state_db, ("tool_executions", "circuit_breaker_events")):
        tel_db = state_db
    else:
        sibling = state_db.parent / "harness_telemetry.db"
        tel_db = sibling if sibling.exists() else DEFAULT_TELEMETRY_DB
    return state_db, tel_db


def _table_cols(conn: sqlite3.Connection, table: str) -> set[str]:
    try:
        if not _has_table(conn, table):
            return set()
        return {str(r[1]) for r in conn.execute(f"PRAGMA table_info({table});").fetchall()}
    except sqlite3.Error as err:
        _log_telemetry("ticker_schema_probe", "warn", table=table, error_type=type(err).__name__)
        return set()


def _query_rows(conn: sqlite3.Connection, sql: str, params: tuple[Any, ...], label: str) -> list[sqlite3.Row]:
    try:
        return conn.execute(sql, params).fetchall()
    except sqlite3.Error as err:
        _log_telemetry(label, "warn", error_type=type(err).__name__)
        return []


def _fmt_elapsed(duration_ms: float) -> str:
    return f"{float(duration_ms) / 1000.0:.1f}s"


def _read_agent_spans(conn: sqlite3.Connection, session_id: str | None) -> list[dict[str, Any]]:
    if not _table_cols(conn, "agent_spans"):
        return []
    where = "WHERE session_id = ?" if session_id else ""
    sql = f"SELECT session_id, status, agent_role, prompt_preview, duration_ms, started_at FROM agent_spans {where} ORDER BY started_at DESC LIMIT 50;"
    rows = _query_rows(conn, sql, (session_id,) if session_id else (), "ticker_read_spans")
    return [
        {
            "timestamp": float(r["started_at"] or 0.0),
            "source": "agent_spans",
            "session_id": str(r["session_id"] or ""),
            "stage": str(r["status"] or "SPAN"),
            "agent": str(r["agent_role"] or "orchestrar"),
            "file": str(r["prompt_preview"] or "-"),
            "elapsed_ms": float(r["duration_ms"] or 0.0),
            "elapsed": _fmt_elapsed(float(r["duration_ms"] or 0.0)),
            "status": str(r["status"] or "running"),
            "detail": str(r["prompt_preview"] or ""),
        }
        for r in rows
    ]


def _read_tool_invocations(conn: sqlite3.Connection, session_id: str | None) -> list[dict[str, Any]]:
    cols = _table_cols(conn, "tool_invocations")
    if not cols:
        return []
    id_col = "session_id" if "session_id" in cols else "conversation_id"
    ts_col = "created_at" if "created_at" in cols else "timestamp"
    where = f"WHERE {id_col} = ?" if session_id else ""
    sql = f"SELECT {id_col} AS sid, tool_name, args_hash, risk_tier, decision, {ts_col} AS ts FROM tool_invocations {where} ORDER BY {ts_col} DESC LIMIT 50;"
    rows = _query_rows(conn, sql, (session_id,) if session_id else (), "ticker_read_invocations")
    return [
        {
            "timestamp": float(r["ts"] or 0.0),
            "source": "tool_invocations",
            "session_id": str(r["sid"] or ""),
            "stage": str(r["decision"] or r["risk_tier"] or "TOOL"),
            "agent": "hook-gate",
            "file": str(r["tool_name"] or "-"),
            "elapsed_ms": 0.0,
            "elapsed": "0.0s",
            "status": str(r["decision"] or ""),
            "detail": f"{r['tool_name']}:{r['args_hash'] or ''}",
        }
        for r in rows
    ]


def _read_tool_executions(conn: sqlite3.Connection, session_id: str | None) -> list[dict[str, Any]]:
    cols = _table_cols(conn, "tool_executions")
    if not cols:
        return []
    ts_col = "created_at" if "created_at" in cols else "timestamp"
    prev_col = "args_preview" if "args_preview" in cols else "tool_name"
    where = "WHERE session_id = ?" if session_id else ""
    sql = f"SELECT session_id, tool_name, {prev_col} AS preview, status, duration_ms, {ts_col} AS ts FROM tool_executions {where} ORDER BY {ts_col} DESC LIMIT 50;"
    rows = _query_rows(conn, sql, (session_id,) if session_id else (), "ticker_read_executions")
    return [
        {
            "timestamp": float(r["ts"] or 0.0),
            "source": "tool_executions",
            "session_id": str(r["session_id"] or ""),
            "stage": str(r["status"] or "EXEC"),
            "agent": str(r["tool_name"] or "tool"),
            "file": str(r["preview"] or r["tool_name"] or "-"),
            "elapsed_ms": float(r["duration_ms"] or 0.0),
            "elapsed": _fmt_elapsed(float(r["duration_ms"] or 0.0)),
            "status": str(r["status"] or "ok"),
            "detail": f"{r['tool_name']}:{r['preview'] or ''}",
        }
        for r in rows
    ]


def _read_breaker_events(conn: sqlite3.Connection, session_id: str | None) -> list[dict[str, Any]]:
    cols = _table_cols(conn, "circuit_breaker_events")
    if not cols:
        return []
    ts_col = "created_at" if "created_at" in cols else "timestamp"
    sig_col = "signature" if "signature" in cols else "''"
    where = "WHERE session_id = ?" if session_id else ""
    sql = f"SELECT session_id, breaker_type, {sig_col} AS sig, action_taken, {ts_col} AS ts FROM circuit_breaker_events {where} ORDER BY {ts_col} DESC LIMIT 50;"
    rows = _query_rows(conn, sql, (session_id,) if session_id else (), "ticker_read_breakers")
    return [
        {
            "timestamp": float(r["ts"] or 0.0),
            "source": "circuit_breaker_events",
            "session_id": str(r["session_id"] or ""),
            "stage": "CIRCUIT_BREAKER",
            "agent": str(r["breaker_type"] or "breaker"),
            "file": str(r["action_taken"] or "-"),
            "elapsed_ms": 0.0,
            "elapsed": "0.0s",
            "status": str(r["action_taken"] or "halt"),
            "detail": f"{r['breaker_type']}:{r['sig'] or ''}:{r['action_taken']}",
        }
        for r in rows
    ]


def format_ticker_line(event: dict[str, Any], tty: bool | None = None) -> str:
    """Format a normalized event into `[STAGE] | [AGENT] | [FILE] | [ELAPSED]`."""
    use_tty = sys.stdout.isatty() if tty is None else bool(tty)
    stage = str(event.get("stage") or "IDLE").replace("|", "/")
    agent = str(event.get("agent") or "orchestrar").replace("|", "/")
    file_path = str(event.get("file") or "-").replace("|", "/")
    if "elapsed" in event and event["elapsed"] is not None:
        elapsed_str = str(event["elapsed"]).replace("|", "/")
    elif isinstance(event.get("elapsed_ms"), (int, float)) and not isinstance(event.get("elapsed_ms"), bool):
        elapsed_str = f"{float(event['elapsed_ms']):.0f}ms"
    else:
        elapsed_str = "0.0s"
    line = f"[{stage}] | [{agent}] | [{file_path}] | [{elapsed_str}]"
    return f"\r\x1b[2K{line}" if use_tty else line


def replay_session(session_id: str, db_path: Path | str | None = None, telemetry_db_path: Path | str | None = None) -> list[dict[str, Any]]:
    """Read state + telemetry WAL tables and return chronologically sorted events."""
    state_db, tel_db = _resolve_db_paths(db_path, telemetry_db_path)
    events: list[dict[str, Any]] = []
    if conn := _open_db(state_db):
        try:
            events.extend(_read_agent_spans(conn, session_id or None))
            events.extend(_read_tool_invocations(conn, session_id or None))
        finally:
            conn.close()
    if tconn := _open_db(tel_db):
        try:
            events.extend(_read_tool_executions(tconn, session_id or None))
            events.extend(_read_breaker_events(tconn, session_id or None))
        finally:
            tconn.close()
    events.sort(key=lambda item: float(item.get("timestamp") or 0.0))
    _log_telemetry("ticker_replay", "ok", session_id=session_id or "*", count=len(events))
    return events


def _emit_output(events: list[dict[str, Any]], as_json: bool, replay: bool) -> None:
    fallback = {"stage": "IDLE", "agent": "orchestrar", "file": "-", "elapsed": "0.0s"}
    if as_json:
        payload: Any = events if replay else (events[-1] if events else fallback)
        sys.stdout.write(json.dumps(payload) + "\n")
        sys.stdout.flush()
        return
    items = events if replay else ([events[-1]] if events else [fallback])
    for ev in items:
        line = format_ticker_line(ev, tty=False if replay else None)
        sys.stdout.write(line + ("\n" if replay or not sys.stdout.isatty() else ""))
    sys.stdout.flush()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="orchestrAR visibility ticker")
    parser.add_argument("--once", action="store_true", help="Poll once and exit")
    parser.add_argument("--watch", action="store_true", help="Continuously poll")
    parser.add_argument("--replay", action="store_true", help="Replay session events")
    parser.add_argument("--session-id", default="", help="Target session ID")
    parser.add_argument("--db", "--db-path", dest="db", default=None, help="Path to harness.db")
    parser.add_argument("--telemetry-db", "--telemetry-db-path", dest="telemetry_db", default=None, help="Path to harness_telemetry.db")
    parser.add_argument("--json", action="store_true", help="Emit JSON output")
    parser.add_argument("--interval", type=float, default=0.05, help="Watch poll interval in seconds")
    parser.add_argument("--max-iterations", type=int, default=1, help="Max poll iterations")
    args = parser.parse_args(argv)
    if args.replay:
        _emit_output(replay_session(args.session_id, args.db, args.telemetry_db), args.json, True)
        return 0
    iterations = max(1, args.max_iterations) if (args.watch or not args.once) else 1
    try:
        for idx in range(iterations):
            _emit_output(replay_session(args.session_id, args.db, args.telemetry_db), args.json, False)
            if args.watch and idx + 1 < iterations:
                time.sleep(max(0.0, args.interval))
    except KeyboardInterrupt:
        return 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
