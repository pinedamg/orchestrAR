#!/usr/bin/env python3
"""
Unit tests for HarnessStateManager (SQLite WAL Mode & Zero-Token Determinism)
"""
from concurrent.futures import ThreadPoolExecutor
import os
import shutil
import tempfile
import unittest
from pathlib import Path

from scripts.harness_state import HarnessStateManager


class TestHarnessStateManager(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.db_path = Path(self.temp_dir) / "test_harness.db"
        self.manager = HarnessStateManager(self.db_path)

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def test_wal_mode_and_tables(self):
        conn = self.manager.get_connection()
        try:
            mode = conn.execute("PRAGMA journal_mode;").fetchone()[0]
            self.assertEqual(mode.lower(), "wal")

            tables = [row[0] for row in conn.execute("SELECT name FROM sqlite_master WHERE type='table';").fetchall()]
            self.assertIn("sessions", tables)
            self.assertIn("checkpoints", tables)
            self.assertIn("subagent_locks", tables)
            self.assertIn("tool_invocations", tables)
        finally:
            conn.close()

    def test_subagent_lock_lifecycle(self):
        # 1. Acquire lock
        self.manager.set_subagent_lock(
            conversation_id="conv-123",
            role="code-engineer",
            parent_id="parent-001",
            ttl_seconds=300.0,
            metadata={"active_count": 1, "must_terminate": True}
        )

        locks = self.manager.get_active_locks()
        self.assertIn("conv-123", locks)
        self.assertEqual(locks["conv-123"]["role"], "code-engineer")
        self.assertEqual(locks["conv-123"]["metadata"]["active_count"], 1)

        # 2. Release lock
        cleared = self.manager.clear_subagent_lock("conv-123")
        self.assertTrue(cleared)

        locks_after = self.manager.get_active_locks()
        self.assertNotIn("conv-123", locks_after)

    def test_checkpoint_save_and_retrieve(self):
        session_id = "sess-abc"
        self.manager.save_checkpoint(
            checkpoint_id="chk-001",
            session_id=session_id,
            step_index=1,
            agent_role="tech-architect",
            state_data={"intent": "implement harness", "artifacts": ["plan.md"]}
        )

        self.manager.save_checkpoint(
            checkpoint_id="chk-002",
            session_id=session_id,
            step_index=2,
            agent_role="code-engineer",
            state_data={"intent": "write code", "artifacts": ["harness_state.py"]}
        )

        latest = self.manager.get_latest_checkpoint(session_id)
        self.assertIsNotNone(latest)
        self.assertEqual(latest["checkpoint_id"], "chk-002")
        self.assertEqual(latest["step_index"], 2)
        self.assertEqual(latest["agent_role"], "code-engineer")
        self.assertEqual(latest["state"]["intent"], "write code")

    def test_dream_consolidation(self):
        # Insert record with older timestamp
        conn = self.manager.get_connection()
        try:
            old_time = 1000.0  # way back in epoch
            conn.execute("INSERT INTO sessions (session_id, created_at, status) VALUES ('old-sess', ?, 'done');", (old_time,))
            conn.execute("INSERT INTO checkpoints (checkpoint_id, session_id, step_index, agent_role, state_json, created_at) VALUES ('old-chk', 'old-sess', 1, 'agent', '{}', ?);", (old_time,))
        finally:
            conn.close()

        pruned = self.manager.consolidate_dream(max_age_days=1.0)
        self.assertGreaterEqual(pruned, 2)

    def test_concurrency_eight_workers_wal_no_database_locked(self):
        def worker_task(worker_id: int):
            mgr = HarnessStateManager(self.db_path)
            for i in range(15):
                conv_id = f"worker-{worker_id}-task-{i}"
                mgr.set_subagent_lock(
                    conversation_id=conv_id,
                    role="modular-coder",
                    parent_id=f"parent-{worker_id}",
                    ttl_seconds=120.0,
                    metadata={"worker": worker_id, "iter": i}
                )
                mgr.record_tool_invocation(
                    session_id=f"session-{worker_id}",
                    tool_name="run_command",
                    args_hash=f"hash-{worker_id}-{i}",
                    risk_tier="test",
                    decision="allow"
                )
                active_locks = mgr.get_active_locks()
                self.assertIn(conv_id, active_locks)

                repeated = mgr.get_recent_repeated_invocations(
                    session_id=f"session-{worker_id}",
                    tool_name="run_command",
                    args_hash=f"hash-{worker_id}-{i}",
                    window_seconds=60.0
                )
                self.assertGreaterEqual(repeated, 1)

                mgr.save_checkpoint(
                    checkpoint_id=f"chk-{worker_id}-{i}",
                    session_id=f"session-{worker_id}",
                    step_index=i,
                    agent_role="modular-coder",
                    state_data={"progress": i}
                )
                latest = mgr.get_latest_checkpoint(f"session-{worker_id}")
                self.assertIsNotNone(latest)

        with ThreadPoolExecutor(max_workers=8) as executor:
            futures = [executor.submit(worker_task, wid) for wid in range(8)]
            for f in futures:
                f.result()

        conn = self.manager.get_connection()
        try:
            count = conn.execute("SELECT COUNT(*) FROM tool_invocations WHERE session_id LIKE 'session-%';").fetchone()[0]
            self.assertEqual(count, 120)
        finally:
            conn.close()


if __name__ == "__main__":
    unittest.main()
