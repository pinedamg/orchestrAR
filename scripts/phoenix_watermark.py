#!/usr/bin/env python3
"""Arize Phoenix Watermark Store.

Manages persistent watermark tracking in SQLite (telemetry_sync_state table)
and optional JSON file for OTLP trace export progress.
"""

import json
import sqlite3
import sys
import time
from pathlib import Path
from typing import Callable, Optional

try:
    from telemetry_manager import emit_telemetry
except ImportError:
    from scripts.telemetry_manager import emit_telemetry

try:
    from phoenix_state_source import STATE_WATERMARK_KEYS
except ImportError:
    from scripts.phoenix_state_source import STATE_WATERMARK_KEYS


class PhoenixWatermarkStore:
    """Encapsulates watermark state persistence across SQLite and JSON files."""

    def __init__(
        self,
        get_conn_fn: Callable[[], sqlite3.Connection],
        watermark_path: Optional[Path] = None,
    ):
        self._get_conn = get_conn_fn
        self.watermark_path = Path(watermark_path) if watermark_path else None
        self.init_db()
        self.watermark: float = self.load_initial_watermark()
        self.tools_rowid: int = self.read_state_watermark("phoenix_tools_rowid")

    def init_db(self) -> None:
        try:
            conn = self._get_conn()
            with conn:
                conn.execute(
                    "CREATE TABLE IF NOT EXISTS telemetry_sync_state ("
                    "key TEXT PRIMARY KEY, last_watermark REAL NOT NULL, updated_at REAL NOT NULL);"
                )
            conn.close()
        except Exception as err:
            emit_telemetry(
                "phoenix_db_init_warning",
                {"error_type": err.__class__.__name__},
                status="error",
            )
            sys.stderr.write(f"[phoenix] db init warning: {err.__class__.__name__}\n")

    def load_initial_watermark(self) -> float:
        if self.watermark_path and self.watermark_path.is_file():
            try:
                data = json.loads(self.watermark_path.read_text(encoding="utf-8"))
                return float(data.get("watermark", 0.0))
            except Exception as err:
                emit_telemetry(
                    "watermark_file_read_failed",
                    {"error_type": err.__class__.__name__},
                    status="warn",
                )
                sys.stderr.write(
                    f"[phoenix] watermark file read failed: {err.__class__.__name__}\n"
                )
        return self.read_db_watermark()

    def read_db_watermark(self) -> float:
        try:
            conn = self._get_conn()
            row = conn.execute(
                "SELECT last_watermark FROM telemetry_sync_state WHERE key = 'phoenix_traces';"
            ).fetchone()
            conn.close()
            if row and row[0] is not None:
                return float(row[0])
        except Exception as err:
            emit_telemetry(
                "watermark_db_read_failed",
                {"error_type": err.__class__.__name__},
                status="warn",
            )
            sys.stderr.write(
                f"[phoenix] watermark db read failed: {err.__class__.__name__}\n"
            )
        return 0.0

    def get_watermark(self) -> float:
        return self.watermark

    def set_watermark(self, new_watermark: float) -> None:
        self.watermark = float(new_watermark)
        self.persist_db_watermark(self.watermark)
        if self.watermark_path:
            self.persist_file_watermark(self.watermark)

    def persist_db_watermark(self, wm: float) -> None:
        try:
            conn = self._get_conn()
            with conn:
                conn.execute(
                    "INSERT INTO telemetry_sync_state (key, last_watermark, updated_at) VALUES ('phoenix_traces', ?, ?) "
                    "ON CONFLICT(key) DO UPDATE SET last_watermark=excluded.last_watermark, updated_at=excluded.updated_at;",
                    (wm, time.time()),
                )
            conn.close()
        except Exception as err:
            emit_telemetry(
                "watermark_db_save_failed",
                {"error_type": err.__class__.__name__},
                status="error",
            )
            sys.stderr.write(
                f"[phoenix] watermark db save failed: {err.__class__.__name__}\n"
            )

    def persist_file_watermark(self, wm: float) -> None:
        try:
            self.watermark_path.parent.mkdir(parents=True, exist_ok=True)
            self.watermark_path.write_text(
                json.dumps({"watermark": wm, "updated_at": time.time()}),
                encoding="utf-8",
            )
        except Exception as err:
            emit_telemetry(
                "watermark_file_save_failed",
                {"error_type": err.__class__.__name__},
                status="error",
            )
            sys.stderr.write(
                f"[phoenix] watermark file save failed: {err.__class__.__name__}\n"
            )

    def read_state_watermark(self, key: str) -> int:
        try:
            conn = self._get_conn()
            row = conn.execute(
                "SELECT last_watermark FROM telemetry_sync_state WHERE key = ?;", (key,)
            ).fetchone()
            conn.close()
            return int(float(row[0])) if row and row[0] is not None else 0
        except Exception:
            return 0

    def write_state_watermark(self, key: str, value: int) -> None:
        try:
            conn = self._get_conn()
            with conn:
                conn.execute(
                    "INSERT INTO telemetry_sync_state (key, last_watermark, updated_at) VALUES (?, ?, ?) "
                    "ON CONFLICT(key) DO UPDATE SET last_watermark=excluded.last_watermark, updated_at=excluded.updated_at;",
                    (key, float(value), time.time()),
                )
            conn.close()
        except Exception as err:
            emit_telemetry(
                "watermark_state_save_failed",
                {"error_type": err.__class__.__name__},
                status="error",
            )
            sys.stderr.write(
                f"[phoenix] state watermark save failed: {err.__class__.__name__}\n"
            )

    def reset_watermarks(self) -> None:
        self.watermark = 0.0
        self.tools_rowid = 0
        self.persist_db_watermark(0.0)
        if self.watermark_path:
            self.persist_file_watermark(0.0)
        for key in STATE_WATERMARK_KEYS.values():
            self.write_state_watermark(key, 0)
