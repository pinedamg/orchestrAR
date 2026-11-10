#!/usr/bin/env python3
"""Harness State Manager (SQLite WAL Edition) - Industrial Agent State Persistence, Checkpointing, Lifecycle Auditing."""
import json, os, sqlite3, sys, time
from pathlib import Path
from typing import Any, Dict, Optional

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from agent_span_lifecycle import (STALE_MAX_AGE_HOURS, backfill_terminal_durations, compute_final_duration, finalize_stale_spans)  # noqa: E402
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

    def _init_db(self) -> None:
        conn = self.get_connection()
        try:
            with conn:
                conn.executescript("""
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
                """)
                self._seed_error_patterns(conn)
        finally:
            conn.close()

    def _seed_error_patterns(self, conn: sqlite3.Connection) -> None:
        try:
            row = conn.execute("SELECT COUNT(*) FROM error_patterns;").fetchone()
            if row and row[0] > 0: return
            candidates = [Path(__file__).resolve().parent.parent / "memory" / "error_patterns.json", Path.cwd() / "memory" / "error_patterns.json", Path.home() / ".agents/memory/error_patterns.json"]
            seed_file = next((p for p in candidates if p.is_file()), None)
            if not seed_file: return
            with open(seed_file, "r", encoding="utf-8") as f:
                data = json.load(f)
            for it in data:
                conn.execute(
                    "INSERT OR IGNORE INTO error_patterns VALUES (?, ?, ?, ?, ?, ?, ?, ?);",
                    (it.get("id"), it.get("signature", ""), it.get("project", "global"), it.get("root_cause", ""), it.get("resolution", ""), 1 if it.get("verified") else 0, str(it.get("last_seen", "")), 1 if it.get("pinned") else 0)
                )
        except Exception as err:
            sys.stderr.write(f"[HarnessState] Error seeding error patterns: {err}\n")

    def _ring_prune(self, conn: sqlite3.Connection) -> None:
        try:
            conn.execute("DELETE FROM tool_invocations WHERE invocation_id NOT IN (SELECT invocation_id FROM tool_invocations ORDER BY created_at DESC LIMIT 1000);")
            conn.execute("DELETE FROM agent_spans WHERE span_id NOT IN (SELECT span_id FROM agent_spans ORDER BY started_at DESC LIMIT 1000);")
            conn.execute("DELETE FROM task_polls WHERE id NOT IN (SELECT id FROM task_polls ORDER BY polled_at DESC LIMIT 1000);")
            if self.db_path.exists() and self.db_path.stat().st_size > 2 * 1024 * 1024:
                conn.execute("PRAGMA wal_checkpoint(TRUNCATE);")
        except Exception as err:
            sys.stderr.write(f"[HarnessState] Ring prune error: {err}\n")

    def set_subagent_lock(self, conversation_id: str, role: str, parent_id: Optional[str] = None, ttl_seconds: float = 600.0, metadata: Optional[Dict[str, Any]] = None) -> None:
        now, expires_at = time.time(), time.time() + ttl_seconds
        status, meta_str = str((metadata or {}).get("status") or "pending"), json.dumps(metadata or {})
        conn = self.get_connection()
        try:
            with conn:
                conn.execute("""
                    INSERT INTO subagent_locks (conversation_id, role, parent_id, status, timestamp, expires_at, metadata_json)
                    VALUES (?, ?, ?, ?, ?, ?, ?)
                    ON CONFLICT(conversation_id) DO UPDATE SET
                        role=excluded.role, parent_id=excluded.parent_id, status=excluded.status,
                        timestamp=excluded.timestamp, expires_at=excluded.expires_at, metadata_json=excluded.metadata_json;
                """, (conversation_id, role, parent_id, status, now, expires_at, meta_str))
        finally:
            conn.close()

    def record_tool_invocation(self, session_id: str, tool_name: str, args_hash: str, risk_tier: str, decision: str) -> None:
        import uuid
        now, inv_id = time.time(), f"inv-{uuid.uuid4().hex[:12]}"
        conn = self.get_connection()
        try:
            with conn:
                conn.execute("INSERT INTO tool_invocations VALUES (?, ?, ?, ?, ?, ?, ?);", (inv_id, session_id, tool_name, args_hash, risk_tier, decision, now))
                self._ring_prune(conn)
        finally:
            conn.close()

    def get_recent_repeated_invocations(self, session_id: str, tool_name: str, args_hash: str, window_seconds: float = 300.0) -> int:
        cutoff = time.time() - window_seconds
        conn = self.get_connection()
        try:
            row = conn.execute("SELECT COUNT(*) FROM tool_invocations WHERE session_id = ? AND tool_name = ? AND args_hash = ? AND created_at >= ?;", (session_id, tool_name, args_hash, cutoff)).fetchone()
            return row[0] if row else 0
        finally:
            conn.close()

    def check_task_poll_breaker(self, task_id: str, caller_id: str, action: str, window_seconds: float = 60.0, threshold: int = 4) -> tuple[bool, int]:
        cutoff = time.time() - window_seconds
        conn = self.get_connection()
        try:
            with conn:
                row = conn.execute("SELECT COUNT(*) FROM task_polls WHERE task_id = ? AND polled_at >= ?;", (task_id, cutoff)).fetchone()
                count = row[0] if row else 0
                if count >= (threshold - 1):
                    return True, count + 1
                conn.execute("INSERT INTO task_polls (task_id, caller_id, action, polled_at) VALUES (?, ?, ?, ?);", (task_id, caller_id, action, time.time()))
                return False, count + 1
        finally:
            conn.close()

    def clear_subagent_lock(self, conversation_id: str) -> bool:
        conn = self.get_connection()
        try:
            with conn:
                cursor = conn.execute("DELETE FROM subagent_locks WHERE conversation_id = ?;", (conversation_id,))
                return cursor.rowcount > 0
        finally:
            conn.close()

    def refresh_subagent_heartbeat(self, conversation_id: str, ttl_seconds: float = 120.0) -> None:
        conn = self.get_connection()
        try:
            with conn:
                conn.execute("UPDATE subagent_locks SET timestamp = ?, expires_at = ? WHERE conversation_id = ?;", (time.time(), time.time() + ttl_seconds, conversation_id))
        finally:
            conn.close()

    def update_lock_status(self, conversation_id: str, status: str) -> None:
        conn = self.get_connection()
        try:
            with conn:
                conn.execute("UPDATE subagent_locks SET status = ? WHERE conversation_id = ?;", (status, conversation_id))
        finally:
            conn.close()

    def check_hitl_approval(self, command_hash: str) -> bool:
        conn = self.get_connection()
        try:
            with conn:
                row = conn.execute("SELECT token FROM hitl_approvals WHERE command_hash = ? AND consumed_at IS NULL LIMIT 1;", (command_hash,)).fetchone()
                if row:
                    conn.execute("UPDATE hitl_approvals SET consumed_at = ? WHERE token = ?;", (time.time(), row[0]))
                    return True
                return False
        finally:
            conn.close()

    def grant_hitl_approval(self, command_hash: str, approved_by: str = "user") -> str:
        import uuid
        token = f"hitl-{int(time.time() * 1000)}-{uuid.uuid4().hex[:6]}"
        now = time.time()
        conn = self.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO hitl_approvals (token, command_hash, approved_by, approver, created_at, expires_at, consumed_at) VALUES (?, ?, ?, ?, ?, ?, NULL);",
                    (token, command_hash, approved_by, approved_by, now, now + 60.0),
                )
            return token
        finally:
            conn.close()

    def grant_hitl_approval_by_session(self, session_id: str, approved_by: str = "hitl_grant") -> Optional[str]:
        conn = self.get_connection()
        try:
            row = conn.execute("SELECT args_hash FROM tool_invocations WHERE session_id = ? AND tool_name = 'run_command' AND decision = 'deny' AND args_hash IS NOT NULL AND args_hash != '' ORDER BY created_at DESC LIMIT 1;", (session_id,)).fetchone()
            return self.grant_hitl_approval(row[0], approved_by=approved_by) if (row and row[0]) else None
        finally:
            conn.close()

    def approve_pending_hitl_commands(self, session_id: str, approved_by: str = "ask_question") -> list[str]:
        cutoff = time.time() - 600.0
        conn = self.get_connection()
        hashes: list[str] = []
        try:
            target = [session_id] if session_id in ("default", "global") else [session_id, "global", "default"]
            placeholders = ",".join("?" for _ in target)
            rows = conn.execute(
                f"""
                SELECT DISTINCT args_hash FROM tool_invocations
                WHERE session_id IN ({placeholders}) AND tool_name = 'run_command'
                  AND decision = 'deny' AND args_hash IS NOT NULL AND args_hash != '' AND created_at >= ?
                ORDER BY CASE WHEN session_id = ? THEN 0 ELSE 1 END,
                         CASE WHEN risk_tier = 'hitl' THEN 0 ELSE 1 END, created_at DESC LIMIT 5;
                """, (*target, cutoff, session_id)
            ).fetchall()
            for r in rows:
                if r[0] and r[0] not in hashes:
                    hashes.append(r[0])
        finally:
            conn.close()
        return [self.grant_hitl_approval(h, approved_by=approved_by) for h in hashes]

    def get_active_locks(self) -> Dict[str, Dict[str, Any]]:
        conn = self.get_connection()
        try:
            with conn:
                conn.execute("DELETE FROM subagent_locks WHERE expires_at < ?;", (time.time(),))
                rows = conn.execute("SELECT * FROM subagent_locks;").fetchall()
                result = {}
                for row in rows:
                    meta = {}
                    if row["metadata_json"]:
                        try: meta = json.loads(row["metadata_json"])
                        except Exception as err: sys.stderr.write(f"[HarnessState] Error decoding metadata: {err}\n")
                    result[row["conversation_id"]] = {
                        "role": row["role"], "parent_id": row["parent_id"], "status": row["status"],
                        "timestamp": row["timestamp"], "expires_at": row["expires_at"], "metadata": meta
                    }
                return result
        finally:
            conn.close()

    def record_agent_span(self, span_id: str, session_id: str, parent_role: str, agent_role: str, status: str = "running", prompt_preview: str = "", response_preview: str = "", est_tokens: int = 0, duration_ms: float = 0.0) -> None:
        now = time.time()
        conn = self.get_connection()
        try:
            with conn:
                conn.execute("""
                    INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    ON CONFLICT(span_id) DO UPDATE SET
                        status=excluded.status, prompt_preview=excluded.prompt_preview,
                        response_preview=excluded.response_preview, est_tokens=excluded.est_tokens,
                        duration_ms=excluded.duration_ms, updated_at=excluded.updated_at;
                """, (span_id, session_id, parent_role, agent_role, status, prompt_preview, response_preview, est_tokens, duration_ms, now, now))
                self._ring_prune(conn)
        finally:
            conn.close()

    def update_agent_span(self, span_id: str, status: Optional[str] = None, response_preview: Optional[str] = None, est_tokens: Optional[int] = None, duration_ms: Optional[float] = None) -> bool:
        conn = self.get_connection()
        try:
            with conn:
                row = conn.execute("SELECT * FROM agent_spans WHERE span_id = ?;", (span_id,)).fetchone()
                if not row: return False
                now = time.time()
                new_status = status if status is not None else row["status"]
                new_resp = response_preview if response_preview is not None else row["response_preview"]
                new_tokens = est_tokens if est_tokens is not None else row["est_tokens"]
                if duration_ms is not None:
                    new_dur = duration_ms
                else:
                    new_dur = compute_final_duration(row["started_at"], now, row["duration_ms"], new_status)
                conn.execute("UPDATE agent_spans SET status=?, response_preview=?, est_tokens=?, duration_ms=?, updated_at=? WHERE span_id=?;", (new_status, new_resp, new_tokens, new_dur, now, span_id))
                return True
        finally:
            conn.close()

    def get_live_dashboard_state(self) -> Dict[str, Any]:
        conn = self.get_connection()
        try:
            active_locks = self.get_active_locks()
            spans = [dict(r) for r in conn.execute("SELECT * FROM agent_spans ORDER BY started_at DESC LIMIT 50;").fetchall()]
            tools = [dict(r) for r in conn.execute("SELECT * FROM tool_invocations ORDER BY created_at DESC LIMIT 50;").fetchall()]
            stats = conn.execute("""
                SELECT COUNT(*) as total, SUM(CASE WHEN decision = 'allow' THEN 1 ELSE 0 END) as allowed,
                       SUM(CASE WHEN decision = 'deny' THEN 1 ELSE 0 END) as denied,
                       SUM(CASE WHEN risk_tier = 'hitl' THEN 1 ELSE 0 END) as hitl_total
                FROM tool_invocations;
            """).fetchone()
            patterns = [dict(r) for r in conn.execute("SELECT * FROM error_patterns ORDER BY pinned DESC, id ASC;").fetchall()]
            db_size = self.db_path.stat().st_size if self.db_path.exists() else 0
            allowed_c, denied_c = stats["allowed"] or 0, stats["denied"] or 0
            return {
                "active_locks": active_locks, "recent_spans": spans, "tool_invocations": tools,
                "gate_metrics": {"total": stats["total"] or 0, "allowed": allowed_c, "denied": denied_c, "hitl_total": stats["hitl_total"] or 0, "savings_tokens": denied_c * 850},
                "db_size_bytes": db_size, "error_patterns": patterns, "timestamp": time.time()
            }
        finally:
            conn.close()

    def get_error_patterns(self) -> list[Dict[str, Any]]:
        conn = self.get_connection()
        try: return [dict(r) for r in conn.execute("SELECT * FROM error_patterns ORDER BY pinned DESC, id ASC;").fetchall()]
        finally: conn.close()

    def save_checkpoint(self, checkpoint_id: str, session_id: str, step_index: int, agent_role: str, state_data: Dict[str, Any]) -> None:
        now, state_json = time.time(), json.dumps(state_data)
        conn = self.get_connection()
        try:
            with conn:
                conn.execute("INSERT INTO sessions (session_id, created_at, status) VALUES (?, ?, 'active') ON CONFLICT(session_id) DO NOTHING;", (session_id, now))
                conn.execute("""
                    INSERT INTO checkpoints (checkpoint_id, session_id, step_index, agent_role, state_json, created_at)
                    VALUES (?, ?, ?, ?, ?, ?)
                    ON CONFLICT(checkpoint_id) DO UPDATE SET state_json=excluded.state_json, created_at=excluded.created_at;
                """, (checkpoint_id, session_id, step_index, agent_role, state_json, now))
        finally:
            conn.close()

    def get_latest_checkpoint(self, session_id: str) -> Optional[Dict[str, Any]]:
        conn = self.get_connection()
        try:
            row = conn.execute("SELECT * FROM checkpoints WHERE session_id = ? ORDER BY step_index DESC, created_at DESC LIMIT 1;", (session_id,)).fetchone()
            return {"checkpoint_id": row["checkpoint_id"], "session_id": row["session_id"], "step_index": row["step_index"], "agent_role": row["agent_role"], "state": json.loads(row["state_json"]), "created_at": row["created_at"]} if row else None
        finally:
            conn.close()

    def reconcile_agent_spans(self, max_age_hours: float = STALE_MAX_AGE_HOURS) -> tuple:
        """Close stale open spans and backfill terminal spans missing a duration."""
        conn = self.get_connection()
        try:
            with conn:
                return (finalize_stale_spans(conn, max_age_hours=max_age_hours),
                        backfill_terminal_durations(conn))
        finally:
            conn.close()

    def abort_subagent(self, conv_id: str) -> bool: return self.hitl.abort_subagent(conv_id)
    def kill_blocked(self) -> list[str]: return self.hitl.kill_blocked()

    def consolidate_dream(self, max_age_days: float = 7.0) -> int:
        cutoff = time.time() - (max_age_days * 86400.0)
        conn = self.get_connection()
        try:
            with conn:
                self.reconcile_agent_spans()
                deleted = sum(conn.execute(f"DELETE FROM {t} WHERE {c} < ?;", (cutoff,)).rowcount for t, c in [
                    ("checkpoints", "created_at"), ("sessions", "created_at"),
                    ("tool_invocations", "created_at"), ("agent_spans", "started_at"),
                    ("task_polls", "polled_at")
                ])
            conn.execute("PRAGMA wal_checkpoint(TRUNCATE);")
            return deleted
        finally:
            conn.close()


if __name__ == "__main__":
    import argparse, hashlib
    parser = argparse.ArgumentParser(description="Harness State Manager CLI")
    parser.add_argument("--dream", action="store_true", help="Run dream memory consolidation")
    parser.add_argument("--finalize-spans", action="store_true", help="Close agent spans stuck running past stale cutoff")
    parser.add_argument("--locks", action="store_true", help="List active subagent locks")
    parser.add_argument("--clear-lock", type=str, help="Clear a specific lock by conversation_id")
    parser.add_argument("--approve-cmd", type=str, help="Grant explicit HITL approval token for a command string")
    parser.add_argument("--hitl-grant", type=str, help="Grant explicit single-use HITL approval token")
    parser.add_argument("--dashboard-state", action="store_true", help="Dump live dashboard state as JSON")
    parser.add_argument("--abort-subagent", type=str, help="Abort a specific subagent")
    parser.add_argument("--kill-blocked", action="store_true", help="Kill all hitl_blocked subagents")
    args = parser.parse_args()

    manager = HarnessStateManager()
    if args.dream: print(f"Consolidation complete: {manager.consolidate_dream()} records pruned.")
    elif args.finalize_spans:
        closed, backfilled = manager.reconcile_agent_spans()
        print(f"Finalized {closed} stale agent spans, backfilled {backfilled} durations.")
    elif args.locks: print(json.dumps(manager.get_active_locks(), indent=2))
    elif args.clear_lock: print(f"Lock {args.clear_lock} cleared: {manager.clear_subagent_lock(args.clear_lock)}")
    elif args.approve_cmd:
        cmd_h = hashlib.sha256(args.approve_cmd.strip().encode("utf-8")).hexdigest()[:16]
        print(f"Granted HITL approval token '{manager.grant_hitl_approval(cmd_h, approved_by='user')}' for command: {args.approve_cmd.strip()}")
    elif args.hitl_grant:
        arg = args.hitl_grant.strip()
        is_hex = len(arg) == 16 and all(c in '0123456789abcdefABCDEF' for c in arg)
        tok = manager.grant_hitl_approval(arg, approved_by="hitl_grant") if is_hex else manager.grant_hitl_approval_by_session(arg, approved_by="hitl_grant")
        print(f"Granted HITL approval token '{tok}' for target: {arg}")
    elif args.abort_subagent:
        manager.abort_subagent(args.abort_subagent)
        print(json.dumps({"status": "aborted", "conversation_id": args.abort_subagent}))
    elif args.kill_blocked:
        killed = manager.kill_blocked()
        print(json.dumps({"status": "killed", "killed_count": len(killed), "conversations": killed}))
    elif args.dashboard_state: print(json.dumps(manager.get_live_dashboard_state(), indent=2))
    else: parser.print_help()
