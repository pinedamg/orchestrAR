#!/usr/bin/env python3
"""HITL State Manager - SQLite WAL State Persistence for Human-in-the-Loop Prompts."""

import json
import os
import sqlite3
import sys
import time
import uuid
from pathlib import Path
from typing import Any, Dict, List, Optional

DEFAULT_DB_PATH = Path.home() / ".agents/run/harness.db"
INIT_SQL = (
    "CREATE TABLE IF NOT EXISTS hitl_questions ("
    "question_id TEXT PRIMARY KEY, session_id TEXT NOT NULL, conversation_id TEXT NOT NULL, "
    "caller_role TEXT NOT NULL DEFAULT 'orchestrar', target_subagent_id TEXT, "
    "question_text TEXT NOT NULL, options_json TEXT, status TEXT NOT NULL DEFAULT 'pending', "
    "answer_text TEXT, skip_reason TEXT, created_at REAL NOT NULL, resolved_at REAL);"
    "CREATE INDEX IF NOT EXISTS idx_hitl_q_status ON hitl_questions (status);"
    "CREATE INDEX IF NOT EXISTS idx_hitl_q_target ON hitl_questions (target_subagent_id);"
    "CREATE TABLE IF NOT EXISTS subagent_locks ("
    "conversation_id TEXT PRIMARY KEY, role TEXT NOT NULL, parent_id TEXT, "
    "status TEXT NOT NULL, timestamp REAL NOT NULL, expires_at REAL NOT NULL, metadata_json TEXT);"
    "CREATE TABLE IF NOT EXISTS agent_spans ("
    "span_id TEXT PRIMARY KEY, session_id TEXT, parent_role TEXT, agent_role TEXT, "
    "status TEXT, prompt_preview TEXT, response_preview TEXT, est_tokens INTEGER, "
    "duration_ms REAL, started_at REAL, updated_at REAL);"
)


class HITLStateManager:
    """Manages transactional HITL questions and subagent block states via SQLite in WAL mode."""

    def __init__(self, db_path: Optional[Path | str] = None):
        env_db = os.environ.get("HARNESS_STATE_DB")
        self.db_path = (
            Path(db_path) if db_path else (Path(env_db) if env_db else DEFAULT_DB_PATH)
        )
        try:
            self.db_path.parent.mkdir(parents=True, exist_ok=True)
        except Exception as err:
            sys.stderr.write(f"[HITLState] DB dir error: {err}\n")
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
                conn.executescript(INIT_SQL)
        finally:
            conn.close()

    def create_question(
        self,
        session_id: str,
        conversation_id: str,
        caller_role: str = "orchestrar",
        target_subagent_id: Optional[str] = None,
        question_text: str = "",
        options: Optional[List[Any]] = None,
    ) -> str:
        qid, now = f"q-{uuid.uuid4().hex[:8]}", time.time()
        opt_json = json.dumps(options) if options is not None else None
        conn = self.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO hitl_questions VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', NULL, NULL, ?, NULL);",
                    (
                        qid,
                        session_id,
                        conversation_id,
                        caller_role,
                        target_subagent_id,
                        question_text,
                        opt_json,
                        now,
                    ),
                )
            return qid
        finally:
            conn.close()

    def resolve_question(self, question_id: str, answer_text: str) -> bool:
        now, conn = time.time(), self.get_connection()
        try:
            with conn:
                return (
                    conn.execute(
                        "UPDATE hitl_questions SET status = 'answered', answer_text = ?, resolved_at = ? WHERE question_id = ?;",
                        (answer_text, now, question_id),
                    ).rowcount
                    > 0
                )
        finally:
            conn.close()

    def skip_question(
        self, question_id: str, skip_reason: str = "user_skipped_tui"
    ) -> bool:
        now, conn = time.time(), self.get_connection()
        try:
            with conn:
                return (
                    conn.execute(
                        "UPDATE hitl_questions SET status = 'skipped', skip_reason = ?, resolved_at = ? WHERE question_id = ?;",
                        (skip_reason, now, question_id),
                    ).rowcount
                    > 0
                )
        finally:
            conn.close()

    def get_question(self, question_id: str) -> Optional[Dict[str, Any]]:
        conn = self.get_connection()
        try:
            row = conn.execute(
                "SELECT * FROM hitl_questions WHERE question_id = ?;", (question_id,)
            ).fetchone()
            return dict(row) if row else None
        finally:
            conn.close()

    def list_pending_questions(self) -> List[Dict[str, Any]]:
        conn = self.get_connection()
        try:
            return [
                dict(r)
                for r in conn.execute(
                    "SELECT * FROM hitl_questions WHERE status = 'pending' ORDER BY created_at ASC;"
                ).fetchall()
            ]
        finally:
            conn.close()

    def mark_subagent_hitl_blocked(
        self,
        conv_id: str,
        question_id: Optional[str] = None,
        reason: Optional[str] = None,
    ) -> None:
        self._update_subagent_and_spans(conv_id, "hitl_blocked")

    def get_blocked_subagents(self) -> List[str]:
        conn = self.get_connection()
        try:
            return [
                r[0]
                for r in conn.execute(
                    "SELECT conversation_id FROM subagent_locks WHERE status = 'hitl_blocked';"
                ).fetchall()
            ]
        finally:
            conn.close()

    def abort_subagent(self, conv_id: str) -> bool:
        return self._update_subagent_and_spans(conv_id, "aborted") > 0

    def kill_blocked(self) -> List[str]:
        blocked = self.get_blocked_subagents()
        for cid in blocked:
            self._update_subagent_and_spans(cid, "aborted")
        return blocked

    def _update_subagent_and_spans(self, conv_id: str, new_status: str) -> int:
        now, conn = time.time(), self.get_connection()
        try:
            with conn:
                c = conn.execute(
                    "UPDATE subagent_locks SET status = ?, timestamp = ? WHERE conversation_id = ?;",
                    (new_status, now, conv_id),
                ).rowcount
                conn.execute(
                    "UPDATE agent_spans SET status = ?, updated_at = ? WHERE span_id = ? OR span_id LIKE ?;",
                    (new_status, now, conv_id, f"{conv_id}:%"),
                )
                return c
        finally:
            conn.close()
