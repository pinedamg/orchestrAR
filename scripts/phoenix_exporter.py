#!/usr/bin/env python3
"""Arize Phoenix & OpenInference Telemetry Exporter Bridge.

Exports SQLite telemetry events from harness_telemetry.db and lifecycle events
from harness.db to Arize Phoenix via OTLP HTTP traces, building a real
AGENT -> subagent -> TOOL -> GUARDRAIL hierarchy.
"""

import argparse
import json
import sqlite3
import sys
import time
from pathlib import Path
from typing import Any, Dict, List, Optional, Union

try:
    from telemetry_manager import emit_telemetry, _resolve_telemetry_db_path
except ImportError:
    from scripts.telemetry_manager import emit_telemetry, _resolve_telemetry_db_path

try:
    from phoenix_span_mappers import (
        _to_span_id,
        _to_trace_id,
        map_auto_healing_event_attributes,
        map_tool_execution_to_openinference_span,
    )
except ImportError:
    from scripts.phoenix_span_mappers import (
        _to_span_id,
        _to_trace_id,
        map_auto_healing_event_attributes,
        map_tool_execution_to_openinference_span,
    )

try:
    from phoenix_transport import (
        RECONCILE_INTERVAL_SECONDS,
        export_spans_to_otlp,
        launch_phoenix_server,
        run_daemon_loop,
        spans_to_otlp_protobuf,
    )
except ImportError:
    from scripts.phoenix_transport import (
        RECONCILE_INTERVAL_SECONDS,
        export_spans_to_otlp,
        launch_phoenix_server,
        run_daemon_loop,
        spans_to_otlp_protobuf,
    )

try:
    from agent_span_lifecycle import (
        STALE_MAX_AGE_HOURS,
        backfill_terminal_durations,
        finalize_stale_spans,
    )
except ImportError:
    from scripts.agent_span_lifecycle import (
        STALE_MAX_AGE_HOURS,
        backfill_terminal_durations,
        finalize_stale_spans,
    )

try:
    from phoenix_watermark import PhoenixWatermarkStore
except ImportError:
    from scripts.phoenix_watermark import PhoenixWatermarkStore

try:
    import phoenix_state_source as pss
except ImportError:
    import scripts.phoenix_state_source as pss

_spans_to_otlp_protobuf = spans_to_otlp_protobuf


class PhoenixExporter:
    """Extracts SQLite telemetry and exports spans to Arize Phoenix / OTLP collector."""

    def __init__(
        self,
        db_path: Optional[Union[Path, str]] = None,
        watermark_path: Optional[Union[Path, str]] = None,
        endpoint: str = "http://localhost:6006/v1/traces",
        state_db_path: Optional[Union[Path, str]] = None,
    ):
        self.db_path = _resolve_telemetry_db_path(db_path)
        self.state_db_path = pss.resolve_state_db_path(state_db_path)
        self.watermark_path = Path(watermark_path) if watermark_path else None
        self.endpoint = endpoint
        self._last_export_ok = True
        self._wm = PhoenixWatermarkStore(self.get_connection, self.watermark_path)

    @property
    def _watermark(self) -> float:
        return self._wm.watermark

    @_watermark.setter
    def _watermark(self, v: float) -> None:
        self._wm.watermark = float(v)

    @property
    def _tools_rowid(self) -> int:
        return self._wm.tools_rowid

    @_tools_rowid.setter
    def _tools_rowid(self, v: int) -> None:
        self._wm.tools_rowid = int(v)

    def get_watermark(self) -> float:
        return self._wm.get_watermark()

    def set_watermark(self, new_watermark: float) -> None:
        self._wm.set_watermark(new_watermark)

    def _read_state_watermark(self, key: str) -> int:
        return self._wm.read_state_watermark(key)

    def _write_state_watermark(self, key: str, value: int) -> None:
        self._wm.write_state_watermark(key, value)

    def reset_watermarks(self) -> None:
        self._wm.reset_watermarks()

    def reconcile_spans(self, max_age_hours: float = STALE_MAX_AGE_HOURS) -> tuple:
        """Close stale agent spans and backfill missing durations in harness.db."""
        state_conn = self.get_state_connection()
        if state_conn is None:
            return (0, 0)
        try:
            with state_conn:
                closed = finalize_stale_spans(state_conn, max_age_hours=max_age_hours)
                backfilled = backfill_terminal_durations(state_conn)
        except sqlite3.Error as err:
            emit_telemetry(
                "phoenix_span_reconcile_failed",
                {"error_type": err.__class__.__name__},
                status="warn",
            )
            sys.stderr.write(
                f"[phoenix] span reconcile failed: {err.__class__.__name__}\n"
            )
            return (0, 0)
        finally:
            state_conn.close()
        emit_telemetry(
            "phoenix_spans_reconciled",
            {"closed": closed, "backfilled": backfilled},
            status="ok",
        )
        return (closed, backfilled)

    def get_connection(self) -> sqlite3.Connection:
        conn = sqlite3.connect(str(self.db_path), timeout=10.0, isolation_level=None)
        conn.execute("PRAGMA journal_mode=WAL;")
        conn.execute("PRAGMA synchronous=NORMAL;")
        conn.execute("PRAGMA busy_timeout=5000;")
        conn.row_factory = sqlite3.Row
        return conn

    def get_state_connection(self) -> Optional[sqlite3.Connection]:
        """Open a read connection to harness.db when the file exists (never creates it)."""
        if not self.state_db_path.is_file():
            return None
        try:
            conn = sqlite3.connect(
                str(self.state_db_path), timeout=5.0, isolation_level=None
            )
            conn.execute("PRAGMA busy_timeout=5000;")
            conn.row_factory = sqlite3.Row
            return conn
        except Exception as err:
            emit_telemetry(
                "phoenix_state_db_connect_failed",
                {"error_type": err.__class__.__name__},
                status="warn",
            )
            sys.stderr.write(
                f"[phoenix] state db connect failed: {err.__class__.__name__}\n"
            )
            return None

    def export_spans_to_otlp(
        self, spans: List[Dict[str, Any]], endpoint: Optional[str] = None
    ) -> bool:
        return export_spans_to_otlp(spans, endpoint=endpoint or self.endpoint)

    def export_spans(self, spans: List[Dict[str, Any]]) -> bool:
        return self.export_spans_to_otlp(spans)

    def drain_telemetry(self, batch_size: int = 50) -> int:
        self._last_export_ok = True
        try:
            conn = self.get_connection()
        except Exception as err:
            emit_telemetry(
                "phoenix_drain_connect_failed",
                {"error_type": err.__class__.__name__},
                status="error",
            )
            sys.stderr.write(
                f"[phoenix] drain connection failed: {err.__class__.__name__}\n"
            )
            return 0
        state_conn = self.get_state_connection()
        try:
            total = self._drain_loop(conn, state_conn, batch_size)
            if self._last_export_ok and state_conn is not None:
                drains = (
                    pss.drain_agent_spans,
                    pss.drain_gate_denials,
                    pss.drain_hitl_approvals,
                )
                for drain in drains:
                    _, ok = drain(
                        conn,
                        state_conn,
                        batch_size,
                        self._read_state_watermark,
                        self._write_state_watermark,
                        self.export_spans,
                    )
                    if not ok:
                        self._last_export_ok = False
                        break
        finally:
            if state_conn is not None:
                state_conn.close()
            conn.close()
        emit_telemetry(
            "phoenix_telemetry_drained",
            {"count": total, "watermark": self._watermark},
            status="ok",
        )
        return total

    def full_resync(self, batch_size: int = 200) -> int:
        """Reset every watermark and re-export the whole history (idempotent by span id)."""
        self.reset_watermarks()
        return self.drain_telemetry(batch_size=batch_size)

    def _drain_loop(
        self,
        conn: sqlite3.Connection,
        state_conn: Optional[sqlite3.Connection],
        batch_size: int,
    ) -> int:
        total = 0
        while True:
            rows = self._fetch_batch(conn, batch_size)
            if not rows:
                break
            session_ids = {str(r["session_id"]) for r in rows}
            index = pss.agent_span_index(state_conn, session_ids)
            bounds = pss.session_bounds(conn, state_conn, session_ids)
            spans = [pss.root_span(sid, index, bounds) for sid in sorted(session_ids)]
            for row in rows:
                payload = dict(row)
                payload["parent_span_id"] = pss.parent_for(
                    index, str(row["session_id"]), float(row["created_at"])
                )
                spans.append(map_tool_execution_to_openinference_span(payload))
            if not self.export_spans(spans):
                self._last_export_ok = False
                break
            self.set_watermark(max(float(r["created_at"]) for r in rows))
            self._tools_rowid = max(int(r["_rowid"]) for r in rows)
            self._write_state_watermark("phoenix_tools_rowid", self._tools_rowid)
            total += len(rows)
            if len(rows) < batch_size:
                break
        return total

    def _fetch_batch(self, conn: sqlite3.Connection, batch_size: int) -> list:
        try:
            cursor = conn.execute(
                """SELECT rowid AS _rowid, execution_id, session_id, tool_name, args_hash,
                          args_preview, status, exit_code, duration_ms,
                          error_type, error_message, created_at
                   FROM tool_executions
                   WHERE created_at > ?1 OR (created_at = ?1 AND rowid > ?2)
                   ORDER BY created_at ASC, rowid ASC LIMIT ?3;""",
                (self.get_watermark(), self._tools_rowid, batch_size),
            )
            return cursor.fetchall()
        except sqlite3.OperationalError as err:
            emit_telemetry(
                "phoenix_drain_query_error",
                {"error_type": err.__class__.__name__},
                status="warn",
            )
            sys.stderr.write(f"[phoenix] fetch batch error: {err.__class__.__name__}\n")
            return []


def drain_telemetry(
    db_path: Optional[Union[Path, str]] = None,
    watermark_path: Optional[Union[Path, str]] = None,
    endpoint: str = "http://localhost:6006/v1/traces",
    batch_size: int = 50,
    state_db_path: Optional[Union[Path, str]] = None,
    full_resync: bool = False,
) -> int:
    """Drain pending telemetry records and export to Phoenix via PhoenixExporter."""
    exporter = PhoenixExporter(
        db_path=db_path,
        watermark_path=watermark_path,
        endpoint=endpoint,
        state_db_path=state_db_path,
    )
    return (
        exporter.full_resync(batch_size=batch_size)
        if full_resync
        else exporter.drain_telemetry(batch_size=batch_size)
    )


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Arize Phoenix & OpenInference Telemetry Exporter"
    )
    parser.add_argument(
        "--drain", action="store_true", help="Drain pending telemetry records"
    )
    parser.add_argument(
        "--daemon", action="store_true", help="Run continuous drain loop"
    )
    parser.add_argument(
        "--server", action="store_true", help="Launch local Arize Phoenix server"
    )
    parser.add_argument(
        "--full-resync",
        action="store_true",
        help="Reset watermarks and re-export full history",
    )
    parser.add_argument(
        "--endpoint",
        default="http://localhost:6006/v1/traces",
        help="OTLP endpoint URL",
    )
    parser.add_argument("--db-path", default=None, help="Path to harness_telemetry.db")
    parser.add_argument(
        "--state-db-path",
        default=None,
        help="Path to harness.db (agent spans, gates, HITL)",
    )
    parser.add_argument(
        "--phoenix-db",
        default=None,
        help="Persistent Phoenix SQLite path (server mode)",
    )
    parser.add_argument("--watermark-path", default=None, help="Path to watermark file")
    parser.add_argument("--batch-size", type=int, default=50, help="Batch size")
    parser.add_argument(
        "--interval", type=float, default=5.0, help="Interval in seconds"
    )
    parser.add_argument(
        "--reconcile-interval",
        type=float,
        default=RECONCILE_INTERVAL_SECONDS,
        help="Seconds between agent span reconciliations (daemon mode, <0 disables)",
    )
    parser.add_argument("--port", type=int, default=6006, help="Phoenix port")
    args = parser.parse_args()
    if args.server:
        return launch_phoenix_server(port=args.port, db_path=args.phoenix_db)
    exporter = PhoenixExporter(
        db_path=args.db_path,
        watermark_path=args.watermark_path,
        endpoint=args.endpoint,
        state_db_path=args.state_db_path,
    )
    if args.full_resync:
        return 0 if exporter.full_resync(batch_size=args.batch_size) >= 0 else 1
    if args.drain:
        return 0 if exporter.drain_telemetry(batch_size=args.batch_size) >= 0 else 1
    if args.daemon:
        return run_daemon_loop(
            exporter, args.interval, args.batch_size, args.reconcile_interval
        )
    parser.print_help()
    return 0


if __name__ == "__main__":
    sys.exit(main())
