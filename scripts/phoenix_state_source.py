#!/usr/bin/env python3
"""Read harness.db lifecycle tables and project them into OpenInference spans.

Sources: agent_spans (AGENT), denied tool_invocations (GUARDRAIL) and
hitl_approvals (GUARDRAIL). Each drain is watermark-driven by source rowid.
"""
import os
import sqlite3
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Set, Tuple, Union

try:
    from phoenix_span_mappers import (
        _root_span_id, _to_span_id, map_agent_span_to_openinference_span,
        map_gate_denial_to_openinference_span, map_hitl_approval_to_openinference_span,
        map_session_root_span,
    )
except ImportError:
    from scripts.phoenix_span_mappers import (
        _root_span_id, _to_span_id, map_agent_span_to_openinference_span,
        map_gate_denial_to_openinference_span, map_hitl_approval_to_openinference_span,
        map_session_root_span,
    )

DEFAULT_STATE_DB = Path.home() / ".agents/run/harness.db"
DENY_DECISIONS = ("deny", "denied", "block", "blocked")
STATE_WATERMARK_KEYS = {
    "agents": "phoenix_agents_rowid",
    "gates": "phoenix_gates_rowid",
    "hitl": "phoenix_hitl_rowid",
}

SpanList = List[Dict[str, Any]]
Exporter = Callable[[SpanList], bool]
WatermarkReader = Callable[[str], int]
WatermarkWriter = Callable[[str, int], None]


def resolve_state_db_path(state_db_path: Optional[Union[Path, str]] = None) -> Path:
    """Resolve the harness state DB path (env HARNESS_STATE_DB, then ~/.agents/run)."""
    if state_db_path:
        return Path(state_db_path)
    env_db = os.environ.get("HARNESS_STATE_DB")
    return Path(env_db) if env_db else DEFAULT_STATE_DB


def _is_denial(decision: Any) -> bool:
    return str(decision or "").lower() in DENY_DECISIONS


def agent_span_index(state_conn: Optional[sqlite3.Connection], session_ids: Set[str]) -> Dict[str, list]:
    """Index agent_spans by session so events can be parented by time window."""
    if state_conn is None or not session_ids:
        return {}
    placeholders = ",".join("?" for _ in session_ids)
    try:
        rows = state_conn.execute(
            f"SELECT span_id, session_id, parent_role, agent_role, status, started_at, updated_at "
            f"FROM agent_spans WHERE session_id IN ({placeholders}) ORDER BY started_at ASC;",
            tuple(session_ids),
        ).fetchall()
    except sqlite3.Error:
        return {}
    index: Dict[str, list] = {}
    for row in rows:
        index.setdefault(str(row["session_id"]), []).append(row)
    return index


def session_bounds(telemetry_conn: sqlite3.Connection, state_conn: Optional[sqlite3.Connection],
                   session_ids: Set[str]) -> Dict[str, list]:
    """Compute session start/end from tool executions and agent spans."""
    bounds: Dict[str, list] = {}
    if not session_ids:
        return bounds
    placeholders = ",".join("?" for _ in session_ids)
    try:
        for row in telemetry_conn.execute(
            f"SELECT session_id, MIN(created_at) AS a, "
            f"MAX(created_at + COALESCE(duration_ms, 0) / 1000.0) AS b FROM tool_executions "
            f"WHERE session_id IN ({placeholders}) GROUP BY session_id;", tuple(session_ids),
        ).fetchall():
            bounds[str(row["session_id"])] = [float(row["a"] or 0.0), float(row["b"] or 0.0)]
    except sqlite3.Error:
        pass
    if state_conn is not None:
        try:
            for row in state_conn.execute(
                f"SELECT session_id, MIN(started_at) AS a, "
                f"MAX(COALESCE(updated_at, started_at), "
                f"    COALESCE(started_at, 0) + COALESCE(duration_ms, 0) / 1000.0) AS b "
                f"FROM agent_spans WHERE session_id IN ({placeholders}) GROUP BY session_id;",
                tuple(session_ids),
            ).fetchall():
                sid = str(row["session_id"])
                start, end = float(row["a"] or 0.0), float(row["b"] or 0.0)
                prev = bounds.get(sid)
                if prev:
                    prev[0] = min(prev[0], start) if prev[0] else start
                    prev[1] = max(prev[1], end)
                else:
                    bounds[sid] = [start, end]
        except sqlite3.Error:
            pass
    return bounds


def root_span(session_id: str, index: Dict[str, list], bounds: Dict[str, list]) -> Dict[str, Any]:
    entries = index.get(session_id) or []
    parent_role = str(entries[0]["parent_role"]) if entries and entries[0]["parent_role"] else "orchestrator"
    start, end = bounds.get(session_id, [0.0, 0.0])
    return map_session_root_span(session_id, parent_role, start, end)


def parent_for(index: Dict[str, list], session_id: str, timestamp: float) -> str:
    """Latest agent span started at or before the event, else the session root."""
    entries = index.get(str(session_id)) or []
    best = None
    for row in entries:
        if float(row["started_at"] or 0.0) <= timestamp:
            best = row
    return _to_span_id(str(best["span_id"])) if best is not None else _root_span_id(session_id)


def _root_spans(session_ids: Set[str], telemetry_conn: sqlite3.Connection,
                state_conn: sqlite3.Connection) -> SpanList:
    index = agent_span_index(state_conn, session_ids)
    bounds = session_bounds(telemetry_conn, state_conn, session_ids)
    return [root_span(sid, index, bounds) for sid in sorted(session_ids)]


def drain_agent_spans(
    telemetry_conn: sqlite3.Connection, state_conn: sqlite3.Connection, batch_size: int,
    read_watermark: WatermarkReader, write_watermark: WatermarkWriter, export_spans: Exporter,
) -> Tuple[int, bool]:
    key = STATE_WATERMARK_KEYS["agents"]
    watermark = read_watermark(key)
    total = 0
    while True:
        try:
            rows = state_conn.execute(
                "SELECT rowid AS _rowid, * FROM agent_spans WHERE rowid > ? ORDER BY rowid ASC LIMIT ?;",
                (watermark, batch_size),
            ).fetchall()
        except sqlite3.Error:
            break
        if not rows:
            break
        session_ids = {str(r["session_id"]) for r in rows}
        index = agent_span_index(state_conn, session_ids)
        spans = _root_spans(session_ids, telemetry_conn, state_conn)
        for row in rows:
            session_id = str(row["session_id"])
            parent_role = str(row["parent_role"] or "")
            parent_span = None
            for candidate in index.get(session_id, []):
                if parent_role and str(candidate["agent_role"]) == parent_role:
                    parent_span = _to_span_id(str(candidate["span_id"]))
                    break
            spans.append(map_agent_span_to_openinference_span(dict(row), parent_span or _root_span_id(session_id)))
        if not export_spans(spans):
            return total, False
        watermark = max(int(r["_rowid"]) for r in rows)
        write_watermark(key, watermark)
        total += len(rows)
        if len(rows) < batch_size:
            break
    return total, True


def drain_gate_denials(
    telemetry_conn: sqlite3.Connection, state_conn: sqlite3.Connection, batch_size: int,
    read_watermark: WatermarkReader, write_watermark: WatermarkWriter, export_spans: Exporter,
) -> Tuple[int, bool]:
    key = STATE_WATERMARK_KEYS["gates"]
    watermark = read_watermark(key)
    total = 0
    while True:
        try:
            rows = state_conn.execute(
                "SELECT rowid AS _rowid, * FROM tool_invocations WHERE rowid > ? ORDER BY rowid ASC LIMIT ?;",
                (watermark, batch_size),
            ).fetchall()
        except sqlite3.Error:
            break
        if not rows:
            break
        denials = [r for r in rows if _is_denial(r["decision"])]
        if denials:
            session_ids = {str(r["session_id"]) for r in denials}
            index = agent_span_index(state_conn, session_ids)
            spans = _root_spans(session_ids, telemetry_conn, state_conn)
            spans.extend(
                map_gate_denial_to_openinference_span(
                    dict(r), parent_for(index, str(r["session_id"]), float(r["created_at"])),
                )
                for r in denials
            )
            if not export_spans(spans):
                return total, False
        watermark = max(int(r["_rowid"]) for r in rows)
        write_watermark(key, watermark)
        total += len(denials)
        if len(rows) < batch_size:
            break
    return total, True


def drain_hitl_approvals(
    telemetry_conn: sqlite3.Connection, state_conn: sqlite3.Connection, batch_size: int,
    read_watermark: WatermarkReader, write_watermark: WatermarkWriter, export_spans: Exporter,
) -> Tuple[int, bool]:
    key = STATE_WATERMARK_KEYS["hitl"]
    watermark = read_watermark(key)
    matches: Dict[str, sqlite3.Row] = {}
    try:
        for row in state_conn.execute(
            "SELECT invocation_id, session_id, args_hash, decision, created_at FROM tool_invocations "
            "WHERE risk_tier = 'hitl' ORDER BY created_at ASC;",
        ).fetchall():
            matches[str(row["args_hash"] or "")] = row
    except sqlite3.Error:
        pass
    total = 0
    while True:
        try:
            rows = state_conn.execute(
                "SELECT rowid AS _rowid, * FROM hitl_approvals WHERE rowid > ? ORDER BY rowid ASC LIMIT ?;",
                (watermark, batch_size),
            ).fetchall()
        except sqlite3.Error:
            break
        if not rows:
            break
        spans: SpanList = []
        has_unmatched = False
        for row in rows:
            match = matches.get(str(row["command_hash"] or ""))
            parent_span = None
            session_id = None
            if match is not None:
                session_id = str(match["session_id"])
                if _is_denial(match["decision"]):
                    parent_span = _to_span_id(str(match["invocation_id"]))
            if parent_span is None:
                has_unmatched = True
                parent_span = _root_span_id("hitl-approvals")
            spans.append(map_hitl_approval_to_openinference_span(dict(row), session_id, parent_span))
        if has_unmatched:
            starts = [float(r["created_at"] or 0.0) for r in rows]
            ends = [
                float(r["consumed_at"]) if r["consumed_at"] not in (None, "") else float(r["created_at"] or 0.0)
                for r in rows
            ]
            spans.append(map_session_root_span("hitl-approvals", "hitl", min(starts), max(ends)))
        if not export_spans(spans):
            return total, False
        watermark = max(int(r["_rowid"]) for r in rows)
        write_watermark(key, watermark)
        total += len(rows)
        if len(rows) < batch_size:
            break
    return total, True
