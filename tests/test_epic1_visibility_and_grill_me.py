#!/usr/bin/env python3
"""EPIC-1 Slices 1.4 & 1.5 RED tests: visibility_ticker and grill_me_gate."""

import hashlib
import io
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import patch

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for _p in (str(REPO_ROOT), str(SCRIPTS_DIR)):
    if _p not in sys.path:
        sys.path.insert(0, _p)


class _TtyStringIO(io.StringIO):
    """StringIO stream simulating an interactive TTY."""

    def isatty(self) -> bool:
        return True


class TestVisibilityTicker(unittest.TestCase):
    """Hermetic unit and CLI tests for scripts/visibility_ticker.py."""

    def setUp(self) -> None:
        self._tmpdir = tempfile.TemporaryDirectory()
        self.db_path = Path(self._tmpdir.name) / "harness.db"
        self.session_id = "sess-vis-1"
        self._seed_telemetry_tables()

    def tearDown(self) -> None:
        self._tmpdir.cleanup()

    def _seed_telemetry_tables(self) -> None:
        from scripts.harness_state import HarnessStateManager
        from scripts.telemetry_manager import HarnessTelemetryManager

        state_mgr = HarnessStateManager(self.db_path)
        telem_mgr = HarnessTelemetryManager(self.db_path)
        t0 = time.time() - 10.0

        with state_mgr.get_connection() as conn:
            conn.execute(
                "INSERT INTO agent_spans (span_id, session_id, parent_role, agent_role, status, "
                "prompt_preview, response_preview, est_tokens, duration_ms, started_at, updated_at) "
                "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);",
                ("sp-1", self.session_id, "orchestrar", "code-engineer", "running", "p", "", 10, 120.0, t0, t0),
            )
            conn.execute(
                "INSERT INTO tool_invocations (invocation_id, session_id, tool_name, args_hash, "
                "risk_tier, decision, created_at) VALUES (?, ?, ?, ?, ?, ?, ?);",
                ("inv-1", self.session_id, "write_file", "scripts/app.py", "write", "allow", t0 + 1.0),
            )
            conn.execute(
                "INSERT INTO agent_spans (span_id, session_id, parent_role, agent_role, status, "
                "prompt_preview, response_preview, est_tokens, duration_ms, started_at, updated_at) "
                "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);",
                ("sp-other", "sess-other", "orchestrar", "qa-auditor", "done", "p", "", 5, 50.0, t0, t0),
            )
        conn.close()

        with telem_mgr.get_connection() as tconn:
            tconn.execute(
                "INSERT INTO tool_executions (execution_id, session_id, tool_name, args_hash, "
                "args_preview, status, exit_code, duration_ms, error_type, error_message, created_at) "
                "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);",
                ("ex-1", self.session_id, "run_command", "abc123", "unittest", "success", 0, 85.0, None, None, t0 + 2.0),
            )
            tconn.execute(
                "INSERT INTO circuit_breaker_events (event_id, session_id, breaker_type, signature, "
                "trigger_count, window_seconds, action_taken, created_at, normalized_hash) "
                "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);",
                ("cb-1", self.session_id, "syntax", "SyntaxError", 3, 60.0, "halt", t0 + 3.0, "nh-1"),
            )
        tconn.close()

    def test_format_ticker_line_uses_four_pipe_delimited_fields(self) -> None:
        from scripts.visibility_ticker import format_ticker_line

        line = format_ticker_line(
            {
                "stage": "TDD-RED",
                "agent": "test-builder",
                "file": "tests/test_auth.py",
                "elapsed": "1.2s",
            }
        )
        for token in ("TDD-RED", "test-builder", "tests/test_auth.py", "1.2s"):
            self.assertIn(token, line)
        self.assertGreaterEqual(line.count("|"), 3)

    def test_tty_uses_ansi_erase_and_non_tty_uses_plain_newline(self) -> None:
        from scripts.visibility_ticker import main

        env = {"HARNESS_STATE_DB": str(self.db_path), "HARNESS_TELEMETRY_DB": str(self.db_path)}
        tty_buf, non_tty_buf = _TtyStringIO(), io.StringIO()
        with patch.dict(os.environ, env, clear=False):
            with patch.object(sys, "argv", ["visibility_ticker.py", "--once"]), redirect_stdout(tty_buf):
                main()
            with patch.object(sys, "argv", ["visibility_ticker.py", "--once"]), redirect_stdout(non_tty_buf):
                main()
        self.assertTrue(tty_buf.getvalue().startswith("\r\x1b[2K"), repr(tty_buf.getvalue()))
        self.assertNotIn("\x1b[2K", non_tty_buf.getvalue())
        self.assertTrue(non_tty_buf.getvalue().endswith("\n"))

    def test_replay_session_reads_all_four_wal_tables_chronologically(self) -> None:
        from scripts.visibility_ticker import replay_session

        with patch.dict(os.environ, {"HARNESS_TELEMETRY_DB": str(self.db_path)}, clear=False):
            events = replay_session(self.session_id, db_path=self.db_path)
        self.assertGreaterEqual(len(events), 4)
        timestamps = [e.get("timestamp", e.get("created_at", e.get("started_at", 0))) for e in events]
        self.assertEqual(timestamps, sorted(timestamps))
        serialized = json.dumps(events)
        self.assertNotIn("sp-other", serialized)
        for marker in ("code-engineer", "write_file", "run_command", "SyntaxError"):
            self.assertIn(marker, serialized)

    def test_cli_once_replay_and_json_flags_exit_zero(self) -> None:
        env = os.environ.copy()
        env["HARNESS_STATE_DB"] = str(self.db_path)
        env["HARNESS_TELEMETRY_DB"] = str(self.db_path)
        script = str(SCRIPTS_DIR / "visibility_ticker.py")

        for args, expect_json in (
            (["--once"], False),
            (["--once", "--json"], True),
            (["--replay", "--session-id", self.session_id], False),
            (["--replay", "--session-id", self.session_id, "--json"], True),
        ):
            res = subprocess.run([sys.executable, script, *args], env=env, capture_output=True, text=True, timeout=10)
            self.assertEqual(res.returncode, 0, f"{args}: {res.stderr}")
            self.assertTrue(res.stdout.strip(), f"Empty output for {args}")
            self.assertNotIn("\x1b[2K", res.stdout)
            if expect_json:
                self.assertIsNotNone(json.loads(res.stdout))
            elif "--replay" in args:
                self.assertIn("|", res.stdout)


class TestGrillMeGate(unittest.TestCase):
    """Hermetic unit tests for scripts/grill_me_gate.py and grill_me_resolutions table."""

    def setUp(self) -> None:
        self._tmpdir = tempfile.TemporaryDirectory()
        self.db_path = Path(self._tmpdir.name) / "harness.db"

    def tearDown(self) -> None:
        self._tmpdir.cleanup()

    def _spawn_payload(self, prompt: str, session_id: str = "sess-g") -> dict:
        return {
            "conversationId": session_id,
            "toolCall": {
                "name": "invoke_subagent",
                "args": {
                    "Subagents": [{"TypeName": "code-engineer", "Prompt": prompt}],
                    "TypeName": "code-engineer",
                    "Prompt": prompt,
                },
            },
        }

    def test_harness_state_creates_grill_me_resolutions_table(self) -> None:
        from scripts.harness_state import HarnessStateManager

        conn = HarnessStateManager(self.db_path).get_connection()
        try:
            row = conn.execute("SELECT name FROM sqlite_master WHERE type='table' AND name='grill_me_resolutions';").fetchone()
        finally:
            conn.close()
        self.assertIsNotNone(row)

    def test_score_ambiguity_distinguishes_vague_and_clear_prompts(self) -> None:
        from scripts.grill_me_gate import score_ambiguity

        vague = score_ambiguity("improve the auth", context=None)
        self.assertGreaterEqual(vague["score"], 0.60)
        self.assertTrue(vague["ambiguous"])

        clear = score_ambiguity(
            "Update scripts/auth_handler.py to validate JWT exp claim and add unit tests in "
            "tests/test_auth_handler.py. Acceptance criteria: expired tokens return 401 and tests pass.",
            context={"target_file": "scripts/auth_handler.py"},
        )
        self.assertLess(clear["score"], 0.60)
        self.assertFalse(clear["ambiguous"])

    def test_check_grill_me_gate_blocks_ambiguous_plan_code_and_spawn(self) -> None:
        from scripts.grill_me_gate import check_grill_me_gate

        vague_prompt = "improve the auth"
        payloads = [
            {
                "conversationId": "s1",
                "prompt": vague_prompt,
                "toolCall": {"name": "write_file", "args": {"Path": "docs/plans/auth_plan.md", "Content": vague_prompt}},
            },
            {
                "conversationId": "s2",
                "prompt": vague_prompt,
                "toolCall": {
                    "name": "write_file",
                    "args": {"Path": "scripts/auth_service.py", "Content": "def auth():\n    return True\n"},
                },
            },
            self._spawn_payload(vague_prompt, "s3"),
        ]
        with patch.dict(os.environ, {"HARNESS_STATE_DB": str(self.db_path)}, clear=False):
            for payload in payloads:
                res = check_grill_me_gate(payload, mode="interactive")
                self.assertEqual(res.get("decision"), "deny", f"Expected deny for {payload}: {res}")

    def test_recording_resolution_in_db_unlocks_grill_me_gate(self) -> None:
        from scripts.grill_me_gate import check_grill_me_gate
        from scripts.harness_state import HarnessStateManager

        vague_prompt = "improve the auth"
        session_id = "sess-resolved"
        full_hash = hashlib.sha256(vague_prompt.strip().encode("utf-8")).hexdigest()
        conn = HarnessStateManager(self.db_path).get_connection()
        try:
            with conn:
                for idx, ph in enumerate((full_hash, full_hash[:16])):
                    conn.execute(
                        "INSERT INTO grill_me_resolutions "
                        "(resolution_id, prompt_hash, session_id, ambiguity_score, answers_json, resolved_by, created_at) "
                        "VALUES (?, ?, ?, ?, ?, ?, ?);",
                        (f"res-{idx}", ph, session_id, 0.85, json.dumps({"target": "scripts/auth.py"}), "user", time.time()),
                    )
        finally:
            conn.close()

        with patch.dict(os.environ, {"HARNESS_STATE_DB": str(self.db_path)}, clear=False):
            res = check_grill_me_gate(self._spawn_payload(vague_prompt, session_id), mode="interactive")
        self.assertEqual(res.get("decision"), "allow", res)

    def test_autonomous_mode_and_env_bypass_grill_me_gate(self) -> None:
        from scripts.grill_me_gate import check_grill_me_gate

        payload = self._spawn_payload("improve the auth", "sess-auto")
        with patch.dict(os.environ, {"HARNESS_STATE_DB": str(self.db_path)}, clear=False):
            self.assertEqual(check_grill_me_gate(payload, mode="autonomous").get("decision"), "allow")
        with patch.dict(os.environ, {"HARNESS_STATE_DB": str(self.db_path), "ORCHESTRAR_MODE": "autonomous"}, clear=False):
            self.assertEqual(check_grill_me_gate(payload).get("decision"), "allow")


if __name__ == "__main__":
    unittest.main()
