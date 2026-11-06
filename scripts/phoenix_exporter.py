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
        OTLPAttributeList, VALID_HEALING_STATUSES, VALID_HEALING_TIERS,
        _root_span_id, _to_span_id, _to_trace_id,
        map_agent_span_to_openinference_span, map_auto_healing_event_attributes,
        map_gate_denial_to_openinference_span, map_hitl_approval_to_openinference_span,
        map_session_root_span, map_tool_execution_to_openinference_span,
    )
except ImportError:
    from scripts.phoenix_span_mappers import (
        OTLPAttributeList, VALID_HEALING_STATUSES, VALID_HEALING_TIERS,
        _root_span_id, _to_span_id, _to_trace_id,
        map_agent_span_to_openinference_span, map_auto_healing_event_attributes,
        map_gate_denial_to_openinference_span, map_hitl_approval_to_openinference_span,
        map_session_root_span, map_tool_execution_to_openinference_span,
    )

try:
    from phoenix_transport import (
        export_spans_to_otlp,
        launch_phoenix_server,
        run_daemon_loop,
        spans_to_otlp_protobuf,
    )
except ImportError:
    from scripts.phoenix_transport import (
        export_spans_to_otlp,
        launch_phoenix_server,
        run_daemon_loop,
        spans_to_otlp_protobuf,
    )

try:
    from phoenix_state_source import (
        DEFAULT_STATE_DB, STATE_WATERMARK_KEYS, agent_span_index,
        drain_agent_spans, drain_gate_denials, drain_hitl_approvals,
        parent_for, resolve_state_db_path, root_span, session_bounds,
    )
except ImportError:
    from scripts.phoenix_state_source import (
        DEFAULT_STATE_DB, STATE_WATERMARK_KEYS, agent_span_index,
        drain_agent_spans, drain_gate_denials, drain_hitl_approvals,
        parent_for, resolve_state_db_path, root_span, session_bounds,
    )

_spans_to_otlp_protobuf = spans_to_otlp_protobuf


class PhoenixExporter:
    """Extracts SQLite telemetry and exports spans to Arize Phoenix / OTLP collector."""

    def __init__(self, db_path: Optional[Union[Path, str]] = None,
                 watermark_path: Optional[Union[Path, str]] = None,
                 endpoint: str = "http://localhost:6006/v1/traces",
                 state_db_path: Optional[Union[Path, str]] = None):
        self.db_path = _resolve_telemetry_db_path(db_path)
        self.state_db_path = resolve_state_db_path(state_db_path)
        self.watermark_path = Path(watermark_path) if watermark_path else None
        self.endpoint = endpoint
        self._last_export_ok = True
        self._init_db()
        self._watermark = self._load_initial_watermark()
        self._tools_rowid = self._read_state_watermark("phoenix_tools_rowid")

    def get_connection(self) -> sqlite3.Connection:
        conn = sqlite3.connect(str(self.db_path), timeout=10.0, isolation_level=None)
        conn.execute("PRAGMA journal_mode=WAL;"); conn.execute("PRAGMA synchronous=NORMAL;"); conn.execute("PRAGMA busy_timeout=5000;")
        conn.row_factory = sqlite3.Row
        return conn

    def get_state_connection(self) -> Optional[sqlite3.Connection]:
        """Open a read connection to harness.db when the file exists (never creates it)."""
        if not self.state_db_path.is_file():
            return None
        try:
            conn = sqlite3.connect(str(self.state_db_path), timeout=5.0, isolation_level=None)
            conn.execute("PRAGMA busy_timeout=5000;")
            conn.row_factory = sqlite3.Row
            return conn
        except Exception as err:
            emit_telemetry("phoenix_state_db_connect_failed", {"error_type": err.__class__.__name__}, status="warn")
            sys.stderr.write(f"[phoenix] state db connect failed: {err.__class__.__name__}\n")
            return None

    def _init_db(self) -> None:
        try:
            conn = self.get_connection()
            with conn: conn.execute("CREATE TABLE IF NOT EXISTS telemetry_sync_state (key TEXT PRIMARY KEY, last_watermark REAL NOT NULL, updated_at REAL NOT NULL);")
            conn.close()
        except Exception as err:
            emit_telemetry("phoenix_db_init_warning", {"error_type": err.__class__.__name__}, status="error")
            sys.stderr.write(f"[phoenix] db init warning: {err.__class__.__name__}\n")

    def _load_initial_watermark(self) -> float:
        if self.watermark_path and self.watermark_path.is_file():
            try:
                data = json.loads(self.watermark_path.read_text(encoding="utf-8"))
                return float(data.get("watermark", 0.0))
            except Exception as err:
                emit_telemetry("watermark_file_read_failed", {"error_type": err.__class__.__name__}, status="warn")
                sys.stderr.write(f"[phoenix] watermark file read failed: {err.__class__.__name__}\n")
        return self._read_db_watermark()

    def _read_db_watermark(self) -> float:
        try:
            conn = self.get_connection()
            row = conn.execute("SELECT last_watermark FROM telemetry_sync_state WHERE key = 'phoenix_traces';").fetchone()
            conn.close()
            if row and row[0] is not None: return float(row[0])
        except Exception as err:
            emit_telemetry("watermark_db_read_failed", {"error_type": err.__class__.__name__}, status="warn")
            sys.stderr.write(f"[phoenix] watermark db read failed: {err.__class__.__name__}\n")
        return 0.0

    def get_watermark(self) -> float: return self._watermark

    def set_watermark(self, new_watermark: float) -> None:
        self._watermark = float(new_watermark)
        self._persist_db_watermark(self._watermark)
        if self.watermark_path: self._persist_file_watermark(self._watermark)

    def _persist_db_watermark(self, wm: float) -> None:
        try:
            conn = self.get_connection()
            with conn: conn.execute("INSERT INTO telemetry_sync_state (key, last_watermark, updated_at) VALUES ('phoenix_traces', ?, ?) ON CONFLICT(key) DO UPDATE SET last_watermark=excluded.last_watermark, updated_at=excluded.updated_at;", (wm, time.time()))
            conn.close()
        except Exception as err:
            emit_telemetry("watermark_db_save_failed", {"error_type": err.__class__.__name__}, status="error")
            sys.stderr.write(f"[phoenix] watermark db save failed: {err.__class__.__name__}\n")

    def _persist_file_watermark(self, wm: float) -> None:
        try:
            self.watermark_path.parent.mkdir(parents=True, exist_ok=True)
            self.watermark_path.write_text(json.dumps({"watermark": wm, "updated_at": time.time()}), encoding="utf-8")
        except Exception as err:
            emit_telemetry("watermark_file_save_failed", {"error_type": err.__class__.__name__}, status="error")
            sys.stderr.write(f"[phoenix] watermark file save failed: {err.__class__.__name__}\n")

    def _read_state_watermark(self, key: str) -> int:
        try:
            conn = self.get_connection()
            row = conn.execute("SELECT last_watermark FROM telemetry_sync_state WHERE key = ?;", (key,)).fetchone()
            conn.close()
            return int(float(row[0])) if row and row[0] is not None else 0
        except Exception:
            return 0

    def _write_state_watermark(self, key: str, value: int) -> None:
        try:
            conn = self.get_connection()
            with conn: conn.execute(
                "INSERT INTO telemetry_sync_state (key, last_watermark, updated_at) VALUES (?, ?, ?) "
                "ON CONFLICT(key) DO UPDATE SET last_watermark=excluded.last_watermark, updated_at=excluded.updated_at;",
                (key, float(value), time.time()),
            )
            conn.close()
        except Exception as err:
            emit_telemetry("watermark_state_save_failed", {"error_type": err.__class__.__name__}, status="error")
            sys.stderr.write(f"[phoenix] state watermark save failed: {err.__class__.__name__}\n")

    def export_spans_to_otlp(self, spans: List[Dict[str, Any]], endpoint: Optional[str] = None) -> bool: return export_spans_to_otlp(spans, endpoint=endpoint or self.endpoint)
    def export_spans(self, spans: List[Dict[str, Any]]) -> bool: return self.export_spans_to_otlp(spans)

    def drain_telemetry(self, batch_size: int = 50) -> int:
        self._last_export_ok = True
        try:
            conn = self.get_connection()
        except Exception as err:
            emit_telemetry("phoenix_drain_connect_failed", {"error_type": err.__class__.__name__}, status="error")
            sys.stderr.write(f"[phoenix] drain connection failed: {err.__class__.__name__}\n")
            return 0
        state_conn = self.get_state_connection()
        try:
            total = self._drain_loop(conn, state_conn, batch_size)
            if self._last_export_ok and state_conn is not None:
                drains = (drain_agent_spans, drain_gate_denials, drain_hitl_approvals)
                for drain in drains:
                    _, ok = drain(conn, state_conn, batch_size, self._read_state_watermark,
                                  self._write_state_watermark, self.export_spans)
                    if not ok:
                        self._last_export_ok = False
                        break
        finally:
            if state_conn is not None:
                state_conn.close()
            conn.close()
        emit_telemetry("phoenix_telemetry_drained", {"count": total, "watermark": self._watermark}, status="ok")
        return total

    def full_resync(self, batch_size: int = 200) -> int:
        """Reset every watermark and re-export the whole history (idempotent by span id)."""
        self.reset_watermarks()
        return self.drain_telemetry(batch_size=batch_size)

    def reset_watermarks(self) -> None:
        self._watermark = 0.0
        self._tools_rowid = 0
        self._persist_db_watermark(0.0)
        if self.watermark_path:
            self._persist_file_watermark(0.0)
        for key in STATE_WATERMARK_KEYS.values():
            self._write_state_watermark(key, 0)

    def _drain_loop(self, conn: sqlite3.Connection, state_conn: Optional[sqlite3.Connection], batch_size: int) -> int:
        total = 0
        while True:
            rows = self._fetch_batch(conn, batch_size)
            if not rows:
                break
            session_ids = {str(r["session_id"]) for r in rows}
            index = agent_span_index(state_conn, session_ids)
            bounds = session_bounds(conn, state_conn, session_ids)
            spans = [root_span(sid, index, bounds) for sid in sorted(session_ids)]
            for row in rows:
                payload = dict(row)
                payload["parent_span_id"] = parent_for(index, str(row["session_id"]), float(row["created_at"]))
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
            emit_telemetry("phoenix_drain_query_error", {"error_type": err.__class__.__name__}, status="warn")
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
        db_path=db_path, watermark_path=watermark_path, endpoint=endpoint, state_db_path=state_db_path,
    )
    return exporter.full_resync(batch_size=batch_size) if full_resync else exporter.drain_telemetry(batch_size=batch_size)


def main() -> int:
    parser = argparse.ArgumentParser(description="Arize Phoenix & OpenInference Telemetry Exporter")
    parser.add_argument("--drain", action="store_true", help="Drain pending telemetry records")
    parser.add_argument("--daemon", action="store_true", help="Run continuous drain loop")
    parser.add_argument("--server", action="store_true", help="Launch local Arize Phoenix server")
    parser.add_argument("--full-resync", action="store_true", help="Reset watermarks and re-export full history")
    parser.add_argument("--endpoint", default="http://localhost:6006/v1/traces", help="OTLP endpoint URL")
    parser.add_argument("--db-path", default=None, help="Path to harness_telemetry.db")
    parser.add_argument("--state-db-path", default=None, help="Path to harness.db (agent spans, gates, HITL)")
    parser.add_argument("--phoenix-db", default=None, help="Persistent Phoenix SQLite path (server mode)")
    parser.add_argument("--watermark-path", default=None, help="Path to watermark file")
    parser.add_argument("--batch-size", type=int, default=50, help="Batch size")
    parser.add_argument("--interval", type=float, default=5.0, help="Interval in seconds")
    parser.add_argument("--port", type=int, default=6006, help="Phoenix port")
    args = parser.parse_args()
    if args.server: return launch_phoenix_server(port=args.port, db_path=args.phoenix_db)
    exporter = PhoenixExporter(
        db_path=args.db_path, watermark_path=args.watermark_path,
        endpoint=args.endpoint, state_db_path=args.state_db_path,
    )
    if args.full_resync: return 0 if exporter.full_resync(batch_size=args.batch_size) >= 0 else 1
    if args.drain: return 0 if exporter.drain_telemetry(batch_size=args.batch_size) >= 0 else 1
    if args.daemon: return run_daemon_loop(exporter, args.interval, args.batch_size)
    parser.print_help()
    return 0


if __name__ == "__main__":
    sys.exit(main())
