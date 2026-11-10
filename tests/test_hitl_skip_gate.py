#!/usr/bin/env python3
"""Hermetic unit tests for HITL Skip Gate, Telemetry, and Lifecycle Controls.

Validates:
1. SQLite WAL schema creation & question lifecycle in hitl_state.py.
2. PostToolUse skip detection in tool_telemetry_gate.py.
3. PreToolUse zero-token denial for hitl_blocked subagents.
4. Bug fix: prevention of premature eviction for waiting_hitl / hitl_blocked.
5. Deterministic CLI controls (--abort-subagent, --kill-blocked).
"""

import json
import os
import sqlite3
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

# Must import target modules (fails cleanly RED when hitl_state does not exist)
from scripts.harness_state import HarnessStateManager
from scripts.hitl_state import HITLStateManager
from scripts.tool_telemetry_gate import tool_telemetry_gate

SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"
HARNESS_STATE_CLI = SCRIPTS_DIR / "harness_state.py"
MANAGE_SUBAGENTS_CLI = SCRIPTS_DIR / "manage_subagents.py"


class TestHITLSkipGate(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.db_path = Path(self.temp_dir.name) / "test_harness.db"
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.db_path),
            "SUBAGENT_STATE_FILE": str(self.state_file),
        }
        self.harness_mgr = HarnessStateManager(db_path=self.db_path)
        self.hitl_mgr = HITLStateManager(db_path=self.db_path)

    def tearDown(self):
        self.temp_dir.cleanup()

    def set_json_state(self, state_dict: dict) -> None:
        self.state_file.parent.mkdir(parents=True, exist_ok=True)
        self.state_file.write_text(json.dumps(state_dict), encoding="utf-8")

    def get_json_state(self) -> dict:
        if self.state_file.exists() and self.state_file.stat().st_size > 0:
            return json.loads(self.state_file.read_text(encoding="utf-8"))
        return {}

    def insert_lock(
        self, conv_id: str, role: str, status: str, offset: float = 0.0
    ) -> None:
        conn = self.hitl_mgr.get_connection()
        try:
            ts = time.time() + offset
            conn.execute(
                "INSERT INTO subagent_locks (conversation_id, role, status, timestamp, expires_at) "
                "VALUES (?, ?, ?, ?, ?);",
                (conv_id, role, status, ts, ts + 300),
            )
        finally:
            conn.close()

    def insert_span(self, span_id: str, role: str, status: str) -> None:
        conn = self.hitl_mgr.get_connection()
        try:
            now = time.time()
            conn.execute(
                "INSERT INTO agent_spans (span_id, agent_role, status, started_at, updated_at) "
                "VALUES (?, ?, ?, ?, ?);",
                (span_id, role, status, now, now),
            )
        finally:
            conn.close()

    def run_lifecycle_gate(self, flag: str, stdin_data: dict) -> dict:
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), flag],
            input=json.dumps(stdin_data),
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"Lifecycle gate failed: {proc.stderr}")
        return json.loads(proc.stdout.strip()) if proc.stdout.strip() else {}

    def run_cli(
        self, script_path: Path, args: list[str]
    ) -> subprocess.CompletedProcess:
        return subprocess.run(
            [sys.executable, str(script_path), *args],
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )

    # 1. SQLite WAL schema creation & question lifecycle
    def test_wal_mode_and_hitl_schema(self):
        conn = self.hitl_mgr.get_connection()
        try:
            mode = conn.execute("PRAGMA journal_mode;").fetchone()[0]
            self.assertEqual(mode.lower(), "wal")
            tables = [
                r[0]
                for r in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table';"
                ).fetchall()
            ]
            self.assertIn("hitl_questions", tables)
            cols = [
                r[1]
                for r in conn.execute("PRAGMA table_info(hitl_questions);").fetchall()
            ]
            for c in [
                "question_id",
                "session_id",
                "conversation_id",
                "status",
                "skip_reason",
                "resolved_at",
            ]:
                self.assertIn(c, cols)
        finally:
            conn.close()

    def test_question_lifecycle_and_skip(self):
        # Pending -> Answered
        qid1 = self.hitl_mgr.create_question(
            session_id="s1",
            conversation_id="c1",
            caller_role="orchestrar",
            target_subagent_id="sub-1",
            question_text="Deploy?",
            options=["y", "n"],
        )
        self.assertTrue(qid1.startswith("q-"))
        self.assertEqual(self.hitl_mgr.get_question(qid1)["status"], "pending")
        self.assertTrue(
            any(
                item["question_id"] == qid1
                for item in self.hitl_mgr.list_pending_questions()
            )
        )

        self.hitl_mgr.resolve_question(qid1, answer_text="yes")
        q1 = self.hitl_mgr.get_question(qid1)
        self.assertEqual(q1["status"], "answered")
        self.assertEqual(q1["answer_text"], "yes")
        self.assertIsNotNone(q1["resolved_at"])

        # Pending -> Skipped
        qid2 = self.hitl_mgr.create_question(
            session_id="s2",
            conversation_id="c2",
            caller_role="orchestrar",
            target_subagent_id="sub-2",
            question_text="Delete?",
        )
        self.hitl_mgr.skip_question(qid2, skip_reason="user_skipped_tui")
        q2 = self.hitl_mgr.get_question(qid2)
        self.assertEqual(q2["status"], "skipped")
        self.assertEqual(q2["skip_reason"], "user_skipped_tui")
        self.assertIsNotNone(q2["resolved_at"])

    def test_mark_subagent_hitl_blocked(self):
        self.insert_lock("sub-blk-99", "modular-coder", "running")
        self.insert_span("sub-blk-99:modular-coder", "modular-coder", "running")

        self.hitl_mgr.mark_subagent_hitl_blocked(
            "sub-blk-99", question_id="q-xyz", reason="user_skipped_tui"
        )
        conn = self.hitl_mgr.get_connection()
        try:
            lock = conn.execute(
                "SELECT status FROM subagent_locks WHERE conversation_id='sub-blk-99';"
            ).fetchone()
            span = conn.execute(
                "SELECT status FROM agent_spans WHERE span_id='sub-blk-99:modular-coder';"
            ).fetchone()
            self.assertEqual(lock["status"], "hitl_blocked")
            self.assertEqual(span["status"], "hitl_blocked")
        finally:
            conn.close()
        self.assertIn("sub-blk-99", self.hitl_mgr.get_blocked_subagents())

    # 2. PostToolUse skip detection
    def test_post_tool_telemetry_skip_detection(self):
        self.insert_lock("sub-tgt-1", "modular-coder", "waiting_hitl")
        self.insert_span("sub-tgt-1:modular-coder", "modular-coder", "waiting_hitl")
        qid = self.hitl_mgr.create_question(
            session_id="s-post",
            conversation_id="c-root",
            caller_role="orchestrar",
            target_subagent_id="sub-tgt-1",
            question_text="Migrate?",
        )

        payload = {
            "execution_id": "exec-1",
            "session_id": "s-post",
            "conversation_id": "c-root",
            "caller_role": "orchestrar",
            "tool_name": "ask_question",
            "args": {"question": "Migrate?", "question_id": qid},
            "result": {"status": "skipped", "skipped": True, "answer": None},
            "duration_ms": 120.0,
        }
        res = tool_telemetry_gate(payload, db_path=self.db_path)
        self.assertEqual(res.get("detected_event"), "hitl_skipped")

        q = self.hitl_mgr.get_question(qid)
        self.assertEqual(q["status"], "skipped")
        self.assertEqual(q["skip_reason"], "user_skipped_tui")

        conn = self.hitl_mgr.get_connection()
        try:
            lock = conn.execute(
                "SELECT status FROM subagent_locks WHERE conversation_id='sub-tgt-1';"
            ).fetchone()
            span = conn.execute(
                "SELECT status FROM agent_spans WHERE span_id='sub-tgt-1:modular-coder';"
            ).fetchone()
            self.assertEqual(lock["status"], "hitl_blocked")
            self.assertEqual(span["status"], "hitl_blocked")
        finally:
            conn.close()

    # 3. PreToolUse zero-token denial
    def test_pre_tool_gate_denies_blocked_and_allows_running(self):
        self.insert_lock("sub-blk-01", "modular-coder", "hitl_blocked")
        self.insert_lock("sub-run-02", "tech-architect", "running")

        # Blocked subagent tool check returns deny (0 tokens)
        res_blk = self.run_lifecycle_gate(
            "--pre-tool-check",
            {
                "conversationId": "sub-blk-01",
                "callerRole": "modular-coder",
                "toolCall": {"name": "run_command", "args": {"CommandLine": "ls"}},
            },
        )
        self.assertEqual(res_blk.get("decision"), "deny")
        self.assertIn("hitl", res_blk.get("reason", "").lower())

        # Sibling running subagent proceeds unimpeded
        res_run = self.run_lifecycle_gate(
            "--pre-tool-check",
            {
                "conversationId": "sub-run-02",
                "callerRole": "tech-architect",
                "toolCall": {"name": "read_file", "args": {"Path": "/tmp/test"}},
            },
        )
        self.assertEqual(res_run.get("decision"), "allow")

    # 4. Eviction bug fix
    def test_waiting_hitl_and_hitl_blocked_not_prematurely_evicted(self):
        stale = time.time() - 600.0
        self.set_json_state(
            {
                "conv-wait": {
                    "role": "code-engineer",
                    "status": "waiting_hitl",
                    "timestamp": stale,
                    "must_terminate": False,
                    "active_count": 0,
                },
                "conv-blk": {
                    "role": "modular-coder",
                    "status": "hitl_blocked",
                    "timestamp": stale,
                    "must_terminate": False,
                    "active_count": 0,
                },
            }
        )
        self.insert_lock("conv-wait", "code-engineer", "waiting_hitl", offset=-600.0)
        self.insert_lock("conv-blk", "modular-coder", "hitl_blocked", offset=-600.0)

        self.run_lifecycle_gate(
            "--pre-tool-check",
            {
                "conversationId": "conv-wait",
                "callerRole": "code-engineer",
                "toolCall": {"name": "ask_question", "args": {}},
            },
        )
        state = self.get_json_state()
        self.assertIn(
            "conv-wait", state, "waiting_hitl was prematurely evicted from state"
        )
        self.assertIn(
            "conv-blk", state, "hitl_blocked was prematurely evicted from state"
        )

    # 5. Fast deterministic CLI controls
    def test_cli_abort_and_kill_blocked(self):
        self.insert_lock("sub-abort-1", "modular-coder", "hitl_blocked")
        self.insert_lock("sub-kill-a", "modular-coder", "hitl_blocked")
        self.insert_lock("sub-kill-b", "tech-researcher", "hitl_blocked")
        self.insert_lock("sub-keep-c", "code-engineer", "running")

        # --abort-subagent in harness_state
        proc = self.run_cli(HARNESS_STATE_CLI, ["--abort-subagent", "sub-abort-1"])
        self.assertEqual(proc.returncode, 0, f"abort failed: {proc.stderr}")
        self.assertEqual(json.loads(proc.stdout.strip()).get("status"), "aborted")

        # --kill-blocked in harness_state
        proc_kill = self.run_cli(HARNESS_STATE_CLI, ["--kill-blocked"])
        self.assertEqual(
            proc_kill.returncode, 0, f"kill-blocked failed: {proc_kill.stderr}"
        )
        self.assertEqual(json.loads(proc_kill.stdout.strip()).get("killed_count"), 2)

        conn = self.hitl_mgr.get_connection()
        try:
            status_map = dict(
                conn.execute(
                    "SELECT conversation_id, status FROM subagent_locks;"
                ).fetchall()
            )
            self.assertEqual(status_map.get("sub-abort-1"), "aborted")
            self.assertEqual(status_map.get("sub-kill-a"), "aborted")
            self.assertEqual(status_map.get("sub-kill-b"), "aborted")
            self.assertEqual(status_map.get("sub-keep-c"), "running")
        finally:
            conn.close()

        # manage_subagents.py CLI verification
        self.assertTrue(
            MANAGE_SUBAGENTS_CLI.exists(), "manage_subagents.py script must exist"
        )
        proc_m = self.run_cli(MANAGE_SUBAGENTS_CLI, ["--list", "--json"])
        self.assertEqual(
            proc_m.returncode, 0, f"manage_subagents --list failed: {proc_m.stderr}"
        )


if __name__ == "__main__":
    unittest.main()
