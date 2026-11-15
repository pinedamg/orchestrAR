#!/usr/bin/env python3
"""Harness State Manager (SQLite WAL Edition) - Industrial Agent State Persistence, Checkpointing, Lifecycle Auditing."""

import json, os, sqlite3, sys, time, uuid
from contextlib import contextmanager
from pathlib import Path
from typing import Any, Dict, Iterator, Optional

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from agent_span_lifecycle import STALE_MAX_AGE_HOURS, backfill_terminal_durations, compute_final_duration, finalize_stale_spans  # noqa: E402
from harness_state_schema import SCHEMA_SQL, build_dashboard_state, run_cli, seed_error_patterns  # noqa: E402
from hitl_state import HITLStateManager  # noqa: E402

DEFAULT_DB_PATH = Path.home() / ".agents/run/harness.db"


class HarnessStateManager:
    """Manages transactional state checkpoints, locks, and spans via SQLite in WAL mode."""

    def __init__(self, db_path: Optional[Path] = None):
        env_db = os.environ.get("HARNESS_STATE_DB")
        self.db_path = Path(db_path) if db_path else (Path(env_db) if env_db else DEFAULT_DB_PATH)
        self._ensure_db_dir()
        self._init_db()
        self.hitl = HITLStateManager(self.db_path)

    def _ensure_db_dir(self) -> None:
        try:
            self.db_path.parent.mkdir(parents=True, exist_ok=True)
        except Exception as err:
            sys.stderr.write(f"[HarnessState] Error creating db dir: {err}\n")

    def get_connection(self) -> sqlite3.Connection:
        conn = sqlite3.connect(str(self.db_path), timeout=10.0, isolation_level=None)
        conn.execute("PRAGMA journal_mode=WAL;")
        conn.execute("PRAGMA synchronous=NORMAL;")
        conn.execute("PRAGMA busy_timeout=5000;")
        conn.row_factory = sqlite3.Row
        return conn

    @contextmanager
    def _connect(self, transactional: bool = False) -> Iterator[sqlite3.Connection]:
        conn = self.get_connection()
        try:
            if transactional:
                with conn:
                    yield conn
            else:
                yield conn
        finally:
            conn.close()

    def _init_db(self) -> None:
        with self._connect(transactional=True) as conn:
            conn.executescript(SCHEMA_SQL)
            seed_error_patterns(conn)

    def _seed_error_patterns(self, conn: sqlite3.Connection) -> None:
        seed_error_patterns(conn)

    def _ring_prune(self, conn: sqlite3.Connection) -> None:
        try:
            conn.execute(
                "DELETE FROM tool_invocations WHERE invocation_id NOT IN (SELECT invocation_id FROM tool_invocations ORDER BY created_at DESC LIMIT 1000);"
            )
            conn.execute(
                "DELETE FROM agent_spans WHERE span_id NOT IN (SELECT span_id FROM agent_spans ORDER BY started_at DESC LIMIT 1000);"
            )
            conn.execute("DELETE FROM task_polls WHERE id NOT IN (SELECT id FROM task_polls ORDER BY polled_at DESC LIMIT 1000);")
            if self.db_path.exists() and self.db_path.stat().st_size > 2 * 1024 * 1024:
                conn.execute("PRAGMA wal_checkpoint(TRUNCATE);")
        except Exception as err:
            sys.stderr.write(f"[HarnessState] Ring prune error: {err}\n")

    def set_subagent_lock(
        self,
        conversation_id: str,
        role: str,
        parent_id: Optional[str] = None,
        ttl_seconds: float = 600.0,
        metadata: Optional[Dict[str, Any]] = None,
    ) -> None:
        now, expires_at = time.time(), time.time() + ttl_seconds
        status, meta_str = str((metadata or {}).get("status") or "pending"), json.dumps(metadata or {})
        with self._connect(transactional=True) as conn:
            conn.execute(
                "INSERT INTO subagent_locks (conversation_id, role, parent_id, status, timestamp, expires_at, metadata_json) "
                "VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(conversation_id) DO UPDATE SET role=excluded.role, "
                "parent_id=excluded.parent_id, status=excluded.status, timestamp=excluded.timestamp, "
                "expires_at=excluded.expires_at, metadata_json=excluded.metadata_json;",
                (conversation_id, role, parent_id, status, now, expires_at, meta_str),
            )

    def record_tool_invocation(self, session_id: str, tool_name: str, args_hash: str, risk_tier: str, decision: str) -> None:
        now, inv_id = time.time(), f"inv-{uuid.uuid4().hex[:12]}"
        with self._connect(transactional=True) as conn:
            conn.execute(
                "INSERT INTO tool_invocations VALUES (?, ?, ?, ?, ?, ?, ?);",
                (inv_id, session_id, tool_name, args_hash, risk_tier, decision, now),
            )
            self._ring_prune(conn)

    def get_recent_repeated_invocations(self, session_id: str, tool_name: str, args_hash: str, window_seconds: float = 300.0) -> int:
        cutoff = time.time() - window_seconds
        with self._connect() as conn:
            row = conn.execute(
                "SELECT COUNT(*) FROM tool_invocations WHERE session_id = ? AND tool_name = ? AND args_hash = ? AND created_at >= ?;",
                (session_id, tool_name, args_hash, cutoff),
            ).fetchone()
            return row[0] if row else 0

    def check_task_poll_breaker(
        self, task_id: str, caller_id: str, action: str, window_seconds: float = 60.0, threshold: int = 4
    ) -> tuple[bool, int]:
        cutoff = time.time() - window_seconds
        with self._connect(transactional=True) as conn:
            row = conn.execute("SELECT COUNT(*) FROM task_polls WHERE task_id = ? AND polled_at >= ?;", (task_id, cutoff)).fetchone()
            count = row[0] if row else 0
            if count >= (threshold - 1):
                return True, count + 1
            conn.execute(
                "INSERT INTO task_polls (task_id, caller_id, action, polled_at) VALUES (?, ?, ?, ?);",
                (task_id, caller_id, action, time.time()),
            )
            return False, count + 1

    def clear_subagent_lock(self, conversation_id: str) -> bool:
        with self._connect(transactional=True) as conn:
            return conn.execute("DELETE FROM subagent_locks WHERE conversation_id = ?;", (conversation_id,)).rowcount > 0

    def refresh_subagent_heartbeat(self, conversation_id: str, ttl_seconds: float = 120.0) -> None:
        with self._connect(transactional=True) as conn:
            conn.execute(
                "UPDATE subagent_locks SET timestamp = ?, expires_at = ? WHERE conversation_id = ?;",
                (time.time(), time.time() + ttl_seconds, conversation_id),
            )

    def update_lock_status(self, conversation_id: str, status: str) -> None:
        with self._connect(transactional=True) as conn:
            conn.execute("UPDATE subagent_locks SET status = ? WHERE conversation_id = ?;", (status, conversation_id))

    def check_hitl_approval(self, command_hash: str, session_id: Optional[str] = None) -> bool:
        now = time.time()
        targets = [command_hash] + ([f"session:{session_id}"] if session_id else [])
        placeholders = ",".join("?" for _ in targets)
        with self._connect(transactional=True) as conn:
            row = conn.execute(
                f"SELECT token FROM hitl_approvals WHERE command_hash IN ({placeholders}) AND consumed_at IS NULL "
                "AND (expires_at IS NULL OR expires_at > ?) ORDER BY created_at DESC LIMIT 1;",
                (*targets, now),
            ).fetchone()
            if row:
                conn.execute("UPDATE hitl_approvals SET consumed_at = ? WHERE token = ?;", (now, row[0]))
                return True
            return False

    def grant_hitl_approval(self, command_hash: str, approved_by: str = "user") -> str:
        token, now = f"hitl-{int(time.time() * 1000)}-{uuid.uuid4().hex[:6]}", time.time()
        with self._connect(transactional=True) as conn:
            conn.execute(
                "INSERT INTO hitl_approvals (token, command_hash, approved_by, approver, created_at, expires_at, consumed_at) VALUES (?, ?, ?, ?, ?, ?, NULL);",
                (token, command_hash, approved_by, approved_by, now, now + 60.0),
            )
            return token

    def grant_hitl_approval_by_session(self, session_id: str, approved_by: str = "hitl_grant") -> Optional[str]:
        with self._connect() as conn:
            row = conn.execute(
                "SELECT args_hash FROM tool_invocations WHERE session_id = ? AND tool_name = 'run_command' "
                "AND decision = 'deny' AND args_hash IS NOT NULL AND args_hash != '' ORDER BY created_at DESC LIMIT 1;",
                (session_id,),
            ).fetchone()
            return self.grant_hitl_approval(row[0], approved_by=approved_by) if (row and row[0]) else None

    def approve_pending_hitl_commands(self, session_id: str, approved_by: str = "ask_question") -> list[str]:
        cutoff = time.time() - 600.0
        target = [session_id] if session_id in ("default", "global") else [session_id, "global", "default"]
        placeholders = ",".join("?" for _ in target)
        with self._connect() as conn:
            rows = conn.execute(
                f"SELECT DISTINCT args_hash FROM tool_invocations WHERE session_id IN ({placeholders}) "
                "AND tool_name = 'run_command' AND decision = 'deny' AND args_hash IS NOT NULL AND args_hash != '' "
                "AND created_at >= ? ORDER BY CASE WHEN session_id = ? THEN 0 ELSE 1 END, "
                "CASE WHEN risk_tier = 'hitl' THEN 0 ELSE 1 END, created_at DESC LIMIT 5;",
                (*target, cutoff, session_id),
            ).fetchall()
        hashes = list(dict.fromkeys(r[0] for r in rows if r[0]))
        return [self.grant_hitl_approval(h, approved_by=approved_by) for h in hashes]

    def get_active_locks(self) -> Dict[str, Dict[str, Any]]:
        with self._connect(transactional=True) as conn:
            conn.execute("DELETE FROM subagent_locks WHERE expires_at < ?;", (time.time(),))
            result = {}
            for row in conn.execute("SELECT * FROM subagent_locks;").fetchall():
                meta = {}
                if row["metadata_json"]:
                    try:
                        meta = json.loads(row["metadata_json"])
                    except Exception as err:
                        sys.stderr.write(f"[HarnessState] Error decoding metadata: {err}\n")
                result[row["conversation_id"]] = {
                    "role": row["role"],
                    "parent_id": row["parent_id"],
                    "status": row["status"],
                    "timestamp": row["timestamp"],
                    "expires_at": row["expires_at"],
                    "metadata": meta,
                }
            return result

    def record_agent_span(
        self,
        span_id: str,
        session_id: str,
        parent_role: str,
        agent_role: str,
        status: str = "running",
        prompt_preview: str = "",
        response_preview: str = "",
        est_tokens: int = 0,
        duration_ms: float = 0.0,
    ) -> None:
        now = time.time()
        with self._connect(transactional=True) as conn:
            conn.execute(
                "INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) "
                "ON CONFLICT(span_id) DO UPDATE SET status=excluded.status, prompt_preview=excluded.prompt_preview, "
                "response_preview=excluded.response_preview, est_tokens=excluded.est_tokens, duration_ms=excluded.duration_ms, updated_at=excluded.updated_at;",
                (span_id, session_id, parent_role, agent_role, status, prompt_preview, response_preview, est_tokens, duration_ms, now, now),
            )
            self._ring_prune(conn)

    def update_agent_span(
        self,
        span_id: str,
        status: Optional[str] = None,
        response_preview: Optional[str] = None,
        est_tokens: Optional[int] = None,
        duration_ms: Optional[float] = None,
    ) -> bool:
        with self._connect(transactional=True) as conn:
            row = conn.execute("SELECT * FROM agent_spans WHERE span_id = ?;", (span_id,)).fetchone()
            if not row:
                return False
            now = time.time()
            new_status = status if status is not None else row["status"]
            new_resp = response_preview if response_preview is not None else row["response_preview"]
            new_tokens = est_tokens if est_tokens is not None else row["est_tokens"]
            new_dur = (
                duration_ms if duration_ms is not None else compute_final_duration(row["started_at"], now, row["duration_ms"], new_status)
            )
            conn.execute(
                "UPDATE agent_spans SET status=?, response_preview=?, est_tokens=?, duration_ms=?, updated_at=? WHERE span_id=?;",
                (new_status, new_resp, new_tokens, new_dur, now, span_id),
            )
            return True

    def get_live_dashboard_state(self) -> Dict[str, Any]:
        active_locks = self.get_active_locks()
        with self._connect() as conn:
            return build_dashboard_state(conn, self.db_path, active_locks, time.time())

    def get_error_patterns(self) -> list[Dict[str, Any]]:
        with self._connect() as conn:
            return [dict(r) for r in conn.execute("SELECT * FROM error_patterns ORDER BY pinned DESC, id ASC;").fetchall()]

    def save_checkpoint(self, checkpoint_id: str, session_id: str, step_index: int, agent_role: str, state_data: Dict[str, Any]) -> None:
        now, state_json = time.time(), json.dumps(state_data)
        with self._connect(transactional=True) as conn:
            conn.execute(
                "INSERT INTO sessions (session_id, created_at, status) VALUES (?, ?, 'active') ON CONFLICT(session_id) DO NOTHING;",
                (session_id, now),
            )
            conn.execute(
                "INSERT INTO checkpoints (checkpoint_id, session_id, step_index, agent_role, state_json, created_at) "
                "VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(checkpoint_id) DO UPDATE SET state_json=excluded.state_json, created_at=excluded.created_at;",
                (checkpoint_id, session_id, step_index, agent_role, state_json, now),
            )

    def get_latest_checkpoint(self, session_id: str) -> Optional[Dict[str, Any]]:
        with self._connect() as conn:
            row = conn.execute(
                "SELECT * FROM checkpoints WHERE session_id = ? ORDER BY step_index DESC, created_at DESC LIMIT 1;", (session_id,)
            ).fetchone()
            return (
                {
                    "checkpoint_id": row["checkpoint_id"],
                    "session_id": row["session_id"],
                    "step_index": row["step_index"],
                    "agent_role": row["agent_role"],
                    "state": json.loads(row["state_json"]),
                    "created_at": row["created_at"],
                }
                if row
                else None
            )

    def reconcile_agent_spans(self, max_age_hours: float = STALE_MAX_AGE_HOURS) -> tuple:
        """Close stale open spans and backfill terminal spans missing a duration."""
        with self._connect(transactional=True) as conn:
            return (finalize_stale_spans(conn, max_age_hours=max_age_hours), backfill_terminal_durations(conn))

    def abort_subagent(self, conv_id: str) -> bool:
        return self.hitl.abort_subagent(conv_id)

    def kill_blocked(self) -> list[str]:
        return self.hitl.kill_blocked()

    def consolidate_dream(self, max_age_days: float = 7.0) -> int:
        cutoff = time.time() - (max_age_days * 86400.0)
        with self._connect(transactional=True) as conn:
            self.reconcile_agent_spans()
            deleted = sum(
                conn.execute(f"DELETE FROM {t} WHERE {c} < ?;", (cutoff,)).rowcount
                for t, c in [
                    ("checkpoints", "created_at"),
                    ("sessions", "created_at"),
                    ("tool_invocations", "created_at"),
                    ("agent_spans", "started_at"),
                    ("task_polls", "polled_at"),
                ]
            )
        with self._connect() as conn:
            conn.execute("PRAGMA wal_checkpoint(TRUNCATE);")
        return deleted


if __name__ == "__main__":
    run_cli(HarnessStateManager)
