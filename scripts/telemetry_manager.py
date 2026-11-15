#!/usr/bin/env python3
"""Harness Telemetry Manager (SQLite WAL Edition)."""

import json, os, sqlite3, sys, time
from pathlib import Path
from typing import Any, Dict, Optional

DEFAULT_TELEMETRY_DB = Path.home() / ".agents/run/harness_telemetry.db"


def emit_telemetry(event: str, context: Dict[str, Any], status: str = "ok") -> None:
    sys.stderr.write(json.dumps({"event": event, "status": status, "timestamp": time.time(), "context": context}) + "\n")


def _resolve_telemetry_db_path(db_path: Optional[Path | str] = None) -> Path:
    if db_path:
        p = Path(db_path)
        try:
            p.parent.mkdir(parents=True, exist_ok=True)
            return p
        except Exception as err:
            sys.stderr.write(f"[telemetry] err: {err}\n")
            return p
    env_db = os.environ.get("HARNESS_TELEMETRY_DB")
    if env_db:
        p = Path(env_db)
        try:
            p.parent.mkdir(parents=True, exist_ok=True)
            return p
        except Exception as err:
            sys.stderr.write(f"[telemetry] env err: {err}\n")
    try:
        DEFAULT_TELEMETRY_DB.parent.mkdir(parents=True, exist_ok=True)
        return DEFAULT_TELEMETRY_DB
    except Exception as err:
        sys.stderr.write(f"[telemetry] fallback: {err}\n")
        return Path("/tmp/harness_telemetry.db")


class HarnessTelemetryManager:
    """Administrates harness_telemetry.db in WAL mode with DBML-compliant tables and ring buffer pruning."""

    def __init__(self, db_path: Optional[Path | str] = None):
        self.db_path = _resolve_telemetry_db_path(db_path)
        self._init_db()

    def get_connection(self) -> sqlite3.Connection:
        conn = sqlite3.connect(str(self.db_path), timeout=10.0, isolation_level=None)
        conn.execute("PRAGMA journal_mode=WAL;")
        conn.execute("PRAGMA synchronous=NORMAL;")
        conn.execute("PRAGMA busy_timeout=5000;")
        conn.row_factory = sqlite3.Row
        return conn

    def _init_db(self) -> None:
        conn = self.get_connection()
        try:
            with conn:
                conn.executescript("""
                    CREATE TABLE IF NOT EXISTS tool_executions (
                        execution_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, tool_name TEXT NOT NULL,
                        args_hash TEXT NOT NULL, args_preview TEXT, status TEXT NOT NULL, exit_code INTEGER,
                        duration_ms REAL NOT NULL DEFAULT 0.0, error_type TEXT, error_message TEXT, created_at REAL NOT NULL
                    );
                    CREATE INDEX IF NOT EXISTS idx_tool_exec_session ON tool_executions (session_id, created_at);
                    CREATE INDEX IF NOT EXISTS idx_tool_exec_dedup ON tool_executions (session_id, tool_name, args_hash, created_at);

                    CREATE TABLE IF NOT EXISTS agent_messages (
                        message_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, sender_role TEXT NOT NULL,
                        recipient_id TEXT NOT NULL, raw_size_bytes INTEGER NOT NULL, sanitized_size_bytes INTEGER NOT NULL,
                        emoji_count INTEGER NOT NULL DEFAULT 0, validation_status TEXT NOT NULL, error_details TEXT, created_at REAL NOT NULL
                    );
                    CREATE INDEX IF NOT EXISTS idx_agent_msg_sender ON agent_messages (session_id, sender_role, created_at);
                    CREATE INDEX IF NOT EXISTS idx_agent_msg_status ON agent_messages (session_id, validation_status);

                    CREATE TABLE IF NOT EXISTS hitl_escalations (
                        escalation_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, subagent_role TEXT NOT NULL,
                        question TEXT NOT NULL, options_json TEXT NOT NULL, target_command_hash TEXT,
                        status TEXT NOT NULL DEFAULT 'pending', created_at REAL NOT NULL, resolved_at REAL, latency_seconds REAL
                    );
                    CREATE INDEX IF NOT EXISTS idx_hitl_session_status ON hitl_escalations (session_id, status);
                    CREATE INDEX IF NOT EXISTS idx_hitl_target_cmd ON hitl_escalations (target_command_hash);

                    CREATE TABLE IF NOT EXISTS circuit_breaker_events (
                        event_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, breaker_type TEXT NOT NULL,
                        signature TEXT NOT NULL, trigger_count INTEGER NOT NULL DEFAULT 1, window_seconds REAL NOT NULL,
                        action_taken TEXT NOT NULL, created_at REAL NOT NULL, normalized_hash TEXT
                    );
                    CREATE INDEX IF NOT EXISTS idx_circuit_breaker_trip ON circuit_breaker_events (session_id, breaker_type, signature, created_at);

                    CREATE TABLE IF NOT EXISTS circuit_breaker_attempts (
                        id TEXT PRIMARY KEY, session_id TEXT NOT NULL, normalized_hash TEXT NOT NULL,
                        success INTEGER NOT NULL DEFAULT 0, created_at REAL NOT NULL
                    );
                    CREATE INDEX IF NOT EXISTS idx_cb_attempts ON circuit_breaker_attempts (session_id, normalized_hash, created_at);

                    CREATE TABLE IF NOT EXISTS dead_letter_spans (
                        span_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, failure_code TEXT NOT NULL,
                        details_json TEXT NOT NULL, created_at REAL NOT NULL
                    );
                    CREATE INDEX IF NOT EXISTS idx_dead_letter_lookup ON dead_letter_spans (session_id, failure_code, created_at);

                    CREATE TABLE IF NOT EXISTS hitl_approvals (
                        token TEXT PRIMARY KEY, command_hash TEXT NOT NULL, approved_by TEXT NOT NULL DEFAULT 'user',
                        approver TEXT NOT NULL DEFAULT 'operator-hitl', created_at REAL NOT NULL, expires_at REAL NOT NULL DEFAULT 0.0, consumed_at REAL
                    );
                    CREATE INDEX IF NOT EXISTS idx_hitl_approvals_cmd ON hitl_approvals (command_hash);

                    CREATE TABLE IF NOT EXISTS prefix_cache_events (
                        event_id TEXT PRIMARY KEY,
                        session_id TEXT NOT NULL,
                        role TEXT NOT NULL,
                        prefix_hash TEXT NOT NULL,
                        cache_hit INTEGER NOT NULL DEFAULT 0,
                        prefix_tokens_est INTEGER NOT NULL DEFAULT 0,
                        suffix_tokens_est INTEGER NOT NULL DEFAULT 0,
                        created_at REAL NOT NULL
                    );
                    CREATE INDEX IF NOT EXISTS idx_prefix_cache_lookup
                        ON prefix_cache_events (session_id, prefix_hash, created_at);
                """)
                existing_cols = {row[1] for row in conn.execute("PRAGMA table_info(circuit_breaker_attempts);").fetchall()}
                for col_name, col_def in (
                    ("state_digest", "TEXT DEFAULT ''"),
                    ("tool_sig", "TEXT DEFAULT ''"),
                    ("prompt_text", "TEXT DEFAULT ''"),
                ):
                    if col_name not in existing_cols:
                        conn.execute(f"ALTER TABLE circuit_breaker_attempts ADD COLUMN {col_name} {col_def};")
        finally:
            conn.close()

    def ring_prune(self, max_events: int = 10000) -> None:
        conn = self.get_connection()
        try:
            with conn:
                for tbl in (
                    "tool_executions",
                    "agent_messages",
                    "circuit_breaker_events",
                    "dead_letter_spans",
                    "hitl_escalations",
                    "prefix_cache_events",
                ):
                    conn.execute(
                        f"DELETE FROM {tbl} WHERE rowid NOT IN (SELECT rowid FROM {tbl} ORDER BY created_at DESC LIMIT ?);", (max_events,)
                    )
        except Exception as err:
            sys.stderr.write(f"[telemetry] Ring prune notice: {err}\n")
        finally:
            conn.close()
