#!/usr/bin/env python3
"""Agent span lifecycle helpers: final durations and stale span reconciliation.

Kept out of HarnessStateManager so the legacy state module stays inside the
god-file budget. Functions receive an open SQLite connection.
"""
import sqlite3
import time
from typing import Any

TERMINAL_SPAN_STATUSES = {
    "completed", "failed", "cancelled", "canceled", "timeout", "abandoned", "done", "success",
}
OPEN_SPAN_STATUSES = ("running", "waiting_hitl")
STALE_SPAN_STATUS = "abandoned"
STALE_MAX_AGE_HOURS = 6.0


def compute_final_duration(
    started_at: float,
    updated_at: float,
    previous_duration_ms: float,
    new_status: str,
) -> float:
    """Return the wall-clock duration for a span status transition.

    Terminal transitions get ``now - started_at`` unless a duration was already
    recorded. Non-terminal statuses keep whatever they had (usually zero).
    """
    status = str(new_status or "").lower()
    previous = float(previous_duration_ms or 0.0)
    if status not in TERMINAL_SPAN_STATUSES:
        return previous
    if previous > 0:
        return previous
    start = float(started_at or 0.0)
    if start <= 0:
        return 0.0
    end = max(float(updated_at or 0.0), start)
    return max(0.0, (end - start) * 1000.0)


def finalize_stale_spans(
    conn: sqlite3.Connection,
    max_age_hours: float = STALE_MAX_AGE_HOURS,
    now: Any = None,
) -> int:
    """Mark abandoned open spans as stale and stamp their final duration."""
    current = float(now if now is not None else time.time())
    cutoff = current - (float(max_age_hours) * 3600.0)
    placeholders = ",".join("?" for _ in OPEN_SPAN_STATUSES)
    rows = conn.execute(
        f"SELECT span_id, started_at, updated_at, duration_ms FROM agent_spans "
        f"WHERE status IN ({placeholders}) AND COALESCE(updated_at, started_at) < ?;",
        (*OPEN_SPAN_STATUSES, cutoff),
    ).fetchall()
    finalized = 0
    for row in rows:
        span_id = row["span_id"] if hasattr(row, "keys") else row[0]
        started_at = row["started_at"] if hasattr(row, "keys") else row[1]
        duration = row["duration_ms"] if hasattr(row, "keys") else row[3]
        # The janitor closes the span now, so elapsed wall clock is measured
        # against sweep time: the span was open until we gave up on it.
        final_duration = compute_final_duration(started_at, current, duration, STALE_SPAN_STATUS)
        conn.execute(
            "UPDATE agent_spans SET status=?, duration_ms=?, updated_at=? WHERE span_id=?;",
            (STALE_SPAN_STATUS, final_duration, current, span_id),
        )
        finalized += 1
    return finalized


def backfill_terminal_durations(conn: sqlite3.Connection) -> int:
    """Stamp durations on legacy terminal spans that were closed without one."""
    placeholders = ",".join("?" for _ in TERMINAL_SPAN_STATUSES)
    cursor = conn.execute(
        "UPDATE agent_spans "
        "SET duration_ms = (updated_at - started_at) * 1000.0 "
        f"WHERE status IN ({placeholders}) "
        "AND COALESCE(duration_ms, 0) <= 0 "
        "AND started_at > 0 AND updated_at > started_at;",
        tuple(sorted(TERMINAL_SPAN_STATUSES)),
    )
    return cursor.rowcount or 0
