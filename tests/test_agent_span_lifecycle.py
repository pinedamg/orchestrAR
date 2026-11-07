#!/usr/bin/env python3
"""Contract tests for agent span lifecycle helpers and span closure."""

import shutil
import sqlite3
import sys
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from scripts.agent_span_lifecycle import (  # noqa: E402
    STALE_SPAN_STATUS,
    backfill_terminal_durations,
    compute_final_duration,
    finalize_stale_spans,
)
from scripts.harness_state import HarnessStateManager  # noqa: E402


class TestComputeFinalDuration(unittest.TestCase):
    def test_terminal_transition_stamps_wall_clock_duration(self):
        self.assertEqual(
            compute_final_duration(1000.0, 1002.5, 0.0, "completed"), 2500.0
        )
        self.assertEqual(compute_final_duration(1000.0, 1002.5, 0.0, "FAILED"), 2500.0)

    def test_non_terminal_status_keeps_previous_duration(self):
        self.assertEqual(compute_final_duration(1000.0, 1002.5, 0.0, "running"), 0.0)
        self.assertEqual(
            compute_final_duration(1000.0, 1002.5, 42.0, "waiting_hitl"), 42.0
        )

    def test_repeated_terminal_update_preserves_first_duration(self):
        self.assertEqual(
            compute_final_duration(1000.0, 9000.0, 2500.0, "completed"), 2500.0
        )

    def test_invalid_start_and_clock_skew_are_clamped(self):
        self.assertEqual(compute_final_duration(0.0, 1000.0, 0.0, "completed"), 0.0)
        self.assertEqual(compute_final_duration(1000.0, 900.0, 0.0, "completed"), 0.0)


class TestFinalizeStaleSpans(unittest.TestCase):
    def setUp(self):
        self.conn = sqlite3.connect(":memory:")
        self.conn.row_factory = sqlite3.Row
        self.conn.execute(
            "CREATE TABLE agent_spans (span_id TEXT PRIMARY KEY, status TEXT, duration_ms REAL,"
            " started_at REAL, updated_at REAL);"
        )

    def tearDown(self):
        self.conn.close()

    def _insert(self, span_id, status, started_at, updated_at, duration_ms=0.0):
        self.conn.execute(
            "INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?);",
            (span_id, status, duration_ms, started_at, updated_at),
        )

    def _status(self, span_id):
        return self.conn.execute(
            "SELECT status, duration_ms FROM agent_spans WHERE span_id = ?;", (span_id,)
        ).fetchone()

    def test_only_open_spans_past_cutoff_are_abandoned(self):
        now = 10_000_000.0
        old = now - (7 * 3600.0)
        fresh = now - 60.0
        self._insert("stale-running", "running", old - 10.0, old)
        self._insert("stale-hitl", "waiting_hitl", old - 20.0, old)
        self._insert("fresh-running", "running", fresh - 5.0, fresh)
        self._insert("old-completed", "completed", old - 10.0, old, 1000.0)

        finalized = finalize_stale_spans(self.conn, max_age_hours=6.0, now=now)

        self.assertEqual(finalized, 2)
        self.assertEqual(self._status("stale-running")["status"], STALE_SPAN_STATUS)
        self.assertEqual(self._status("stale-hitl")["status"], STALE_SPAN_STATUS)
        self.assertGreater(self._status("stale-running")["duration_ms"], 0.0)
        self.assertEqual(self._status("fresh-running")["status"], "running")
        self.assertEqual(self._status("fresh-running")["duration_ms"], 0.0)
        self.assertEqual(self._status("old-completed")["duration_ms"], 1000.0)

    def test_second_sweep_is_idempotent(self):
        now = 10_000_000.0
        old = now - (7 * 3600.0)
        self._insert("stale-running", "running", old - 10.0, old)
        finalize_stale_spans(self.conn, max_age_hours=6.0, now=now)
        first = self._status("stale-running")["duration_ms"]

        self.assertEqual(finalize_stale_spans(self.conn, max_age_hours=6.0, now=now), 0)
        self.assertEqual(self._status("stale-running")["duration_ms"], first)


class TestSpanClosureIntegration(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.manager = HarnessStateManager(Path(self.temp_dir) / "harness.db")

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def _span(self, span_id):
        conn = self.manager.get_connection()
        try:
            return conn.execute(
                "SELECT * FROM agent_spans WHERE span_id = ?;", (span_id,)
            ).fetchone()
        finally:
            conn.close()

    def test_terminal_update_closes_span_with_duration(self):
        self.manager.record_agent_span(
            "sess-1:dev", "sess-1", "orchestrar", "dev", status="running"
        )
        self.assertEqual(self._span("sess-1:dev")["duration_ms"], 0.0)

        self.assertTrue(
            self.manager.update_agent_span(
                "sess-1:dev", status="completed", response_preview="done"
            )
        )
        span = self._span("sess-1:dev")
        self.assertEqual(span["status"], "completed")
        self.assertGreater(span["duration_ms"], 0.0)

        first = span["duration_ms"]
        self.manager.update_agent_span("sess-1:dev", status="completed")
        self.assertEqual(self._span("sess-1:dev")["duration_ms"], first)

    def test_running_update_stays_open(self):
        self.manager.record_agent_span(
            "sess-2:dev", "sess-2", "orchestrar", "dev", status="running"
        )
        self.manager.update_agent_span(
            "sess-2:dev", status="running", response_preview="working"
        )
        span = self._span("sess-2:dev")
        self.assertEqual(span["status"], "running")
        self.assertEqual(span["duration_ms"], 0.0)

    def test_stale_hitl_span_is_finalized_by_manager(self):
        old = time.time() - (7 * 3600.0)
        conn = self.manager.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);",
                    (
                        "sess-3:qa",
                        "sess-3",
                        "orchestrar",
                        "qa",
                        "waiting_hitl",
                        "",
                        "",
                        0,
                        0.0,
                        old,
                        old,
                    ),
                )
        finally:
            conn.close()

        closed, _ = self.manager.reconcile_agent_spans(max_age_hours=6.0)
        self.assertEqual(closed, 1)
        span = self._span("sess-3:qa")
        self.assertEqual(span["status"], STALE_SPAN_STATUS)
        self.assertGreater(span["duration_ms"], 0.0)

    def test_legacy_terminal_spans_get_backfilled_duration(self):
        old = time.time() - 3600.0
        conn = self.manager.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);",
                    (
                        "sess-4:dev",
                        "sess-4",
                        "orchestrar",
                        "dev",
                        "completed",
                        "",
                        "ok",
                        0,
                        0.0,
                        old,
                        old + 2.0,
                    ),
                )
        finally:
            conn.close()

        closed, backfilled = self.manager.reconcile_agent_spans(max_age_hours=6.0)
        self.assertEqual((closed, backfilled), (0, 1))
        self.assertEqual(self._span("sess-4:dev")["duration_ms"], 2000.0)


class TestBackfillTerminalDurations(unittest.TestCase):
    def setUp(self):
        self.conn = sqlite3.connect(":memory:")
        self.conn.row_factory = sqlite3.Row
        self.conn.execute(
            "CREATE TABLE agent_spans (span_id TEXT PRIMARY KEY, status TEXT, duration_ms REAL,"
            " started_at REAL, updated_at REAL);"
        )

    def tearDown(self):
        self.conn.close()

    def _insert(self, span_id, status, started_at, updated_at, duration_ms=0.0):
        self.conn.execute(
            "INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?);",
            (span_id, status, duration_ms, started_at, updated_at),
        )

    def test_backfills_zero_duration_terminal_spans_only(self):
        self._insert("legacy-completed", "completed", 1000.0, 1002.0)
        self._insert("legacy-failed", "failed", 1000.0, 1003.5)
        self._insert("already-timed", "completed", 1000.0, 1010.0, 500.0)
        self._insert("still-running", "running", 1000.0, 1001.0)
        self._insert("never-updated", "completed", 1000.0, 1000.0)

        self.assertEqual(backfill_terminal_durations(self.conn), 2)

        rows = {
            row["span_id"]: row["duration_ms"]
            for row in self.conn.execute(
                "SELECT span_id, duration_ms FROM agent_spans;"
            )
        }
        self.assertEqual(rows["legacy-completed"], 2000.0)
        self.assertEqual(rows["legacy-failed"], 3500.0)
        self.assertEqual(rows["already-timed"], 500.0)
        self.assertEqual(rows["still-running"], 0.0)
        self.assertEqual(rows["never-updated"], 0.0)
        self.assertEqual(backfill_terminal_durations(self.conn), 0)


class TestDaemonSpanReconcile(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.state_db_path = Path(self.temp_dir) / "harness.db"
        self.telemetry_db_path = Path(self.temp_dir) / "harness_telemetry.db"
        self.state_manager = HarnessStateManager(self.state_db_path)

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def test_daemon_reconciles_spans_on_schedule(self):
        import phoenix_transport
        from phoenix_transport import run_daemon_loop

        fake_exporter = MagicMock()
        fake_exporter.endpoint = "http://localhost:6006/v1/traces"
        fake_exporter.drain_telemetry = MagicMock(return_value=0)
        fake_exporter.reconcile_spans = MagicMock(return_value=(0, 0))

        with patch.object(
            phoenix_transport.time, "sleep", side_effect=KeyboardInterrupt
        ):
            run_daemon_loop(
                fake_exporter, interval=1.0, batch_size=10, reconcile_interval=0.0
            )

        self.assertTrue(fake_exporter.reconcile_spans.called)

    def test_daemon_skips_reconcile_when_disabled(self):
        import phoenix_transport
        from phoenix_transport import run_daemon_loop

        fake_exporter = MagicMock()
        fake_exporter.endpoint = "http://localhost:6006/v1/traces"
        fake_exporter.drain_telemetry = MagicMock(return_value=0)
        fake_exporter.reconcile_spans = MagicMock(return_value=(0, 0))

        with patch.object(
            phoenix_transport.time, "sleep", side_effect=KeyboardInterrupt
        ):
            run_daemon_loop(
                fake_exporter, interval=1.0, batch_size=10, reconcile_interval=-1.0
            )

        fake_exporter.reconcile_spans.assert_not_called()

    def test_exporter_reconcile_closes_stale_spans(self):
        from phoenix_exporter import PhoenixExporter

        stale_time = time.time() - (7 * 3600.0)
        conn = self.state_manager.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);",
                    (
                        "span-stale-daemon",
                        "sess-reconcile-1",
                        "orchestrar",
                        "agent-worker",
                        "running",
                        "start task",
                        "",
                        0,
                        0.0,
                        stale_time,
                        stale_time,
                    ),
                )
        finally:
            conn.close()

        exporter = PhoenixExporter(
            db_path=self.telemetry_db_path,
            state_db_path=self.state_db_path,
        )
        exporter.reconcile_spans(max_age_hours=6.0)

        read_conn = sqlite3.connect(str(self.state_db_path))
        read_conn.row_factory = sqlite3.Row
        try:
            row = read_conn.execute(
                "SELECT status, duration_ms FROM agent_spans WHERE span_id = ?;",
                ("span-stale-daemon",),
            ).fetchone()
            self.assertIsNotNone(row)
            self.assertEqual(row["status"], STALE_SPAN_STATUS)
            self.assertGreater(row["duration_ms"], 0.0)
        finally:
            read_conn.close()


if __name__ == "__main__":
    unittest.main()
