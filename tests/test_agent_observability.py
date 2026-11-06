#!/usr/bin/env python3
"""Unit and integration tests for Observability and Auto-Healing Architecture (TDD RED)."""
import json
import os
import shutil
import sqlite3
import sys
import tempfile
import time
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.append(str(SCRIPTS_DIR))

try:
    from agent_observability import (
        HarnessTelemetryManager,
        HITLApprovalManager,
        SemanticCircuitBreaker,
        lint_agent_response,
        sanitize_agent_message,
        tool_telemetry_gate,
    )
except ImportError:
    try:
        from scripts.agent_observability import (
            HarnessTelemetryManager,
            HITLApprovalManager,
            SemanticCircuitBreaker,
            lint_agent_response,
            sanitize_agent_message,
            tool_telemetry_gate,
        )
    except ImportError:
        HarnessTelemetryManager = None
        HITLApprovalManager = None
        SemanticCircuitBreaker = None
        lint_agent_response = None
        sanitize_agent_message = None
        tool_telemetry_gate = None


class TestAgentObservability(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.db_path = Path(self.temp_dir) / "harness_telemetry.db"

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def test_telemetry_db_initialization_and_wal(self):
        """Verify that harness_telemetry.db is created with PRAGMA journal_mode=WAL and the required tables."""
        self.assertIsNotNone(
            HarnessTelemetryManager,
            "scripts.agent_observability.HarnessTelemetryManager not implemented",
        )
        manager = HarnessTelemetryManager(db_path=self.db_path)
        conn = manager.get_connection()
        try:
            mode = conn.execute("PRAGMA journal_mode;").fetchone()[0]
            self.assertEqual(mode.lower(), "wal", "Database must be initialized in WAL mode")

            tables = {
                row[0]
                for row in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table';"
                ).fetchall()
            }
            required_tables = {
                "tool_executions",
                "agent_messages",
                "hitl_escalations",
                "circuit_breaker_events",
                "dead_letter_spans",
            }
            missing_tables = required_tables - tables
            self.assertFalse(
                missing_tables,
                f"Missing required tables in harness_telemetry.db: {missing_tables}",
            )
        finally:
            conn.close()

    def test_agent_response_linter_tier1_strip_emojis_and_chatter(self):
        """Verify that sanitize_agent_message strips unicode emojis and chatter wrappers while keeping the JSON payload intact."""
        self.assertIsNotNone(
            sanitize_agent_message,
            "scripts.agent_observability.sanitize_agent_message not implemented",
        )
        raw_message = (
            "🚀 Hey boss! Here is the completed payload:\n\n"
            "```json\n"
            "{\n"
            '  "test_file": "tests/test_foo.py",\n'
            '  "test_status": "RED",\n'
            '  "expected_failure_reason": "Contract assertion failure: timeout"\n'
            "}\n"
            "```\n\n"
            "Hope this helps! Let me know if you need any adjustments. 🤖✨👍"
        )
        sanitized = sanitize_agent_message(raw_message)

        # Must not contain emojis
        emojis = ["🚀", "🤖", "✨", "👍"]
        for emoji in emojis:
            self.assertNotIn(emoji, sanitized, f"Sanitizer did not strip emoji: {emoji}")

        # Must not contain polite chatter prefixes/suffixes
        self.assertNotIn("Hey boss", sanitized)
        self.assertNotIn("Hope this helps", sanitized)

        # Must retain valid, parseable JSON payload with exact keys
        try:
            data = json.loads(sanitized) if isinstance(sanitized, str) else sanitized
        except json.JSONDecodeError as err:
            self.fail(f"Sanitized message is not valid JSON: {err}. Message content: {sanitized}")

        self.assertEqual(data.get("test_file"), "tests/test_foo.py")
        self.assertEqual(data.get("test_status"), "RED")
        self.assertEqual(data.get("expected_failure_reason"), "Contract assertion failure: timeout")

    def test_agent_response_linter_tier2_structural_rejection(self):
        """Verify that a message with a broken schema returns a dict with status='rejected', 'missing_keys', 'expected_schema'."""
        self.assertIsNotNone(
            lint_agent_response,
            "scripts.agent_observability.lint_agent_response not implemented",
        )
        broken_payload = {
            "test_file": "tests/test_service.py",
            "unrelated_key": "junk_data",
        }
        res = lint_agent_response(role="test-builder", payload=broken_payload)

        self.assertIsInstance(res, dict, "Linter must return a dictionary result")
        self.assertEqual(res.get("status"), "rejected", "Broken schema must have status='rejected'")
        self.assertIn("missing_keys", res, "Rejected result must specify 'missing_keys'")
        self.assertIn("expected_schema", res, "Rejected result must specify 'expected_schema'")

        missing = res["missing_keys"]
        self.assertIn("test_status", missing, "missing_keys must include 'test_status'")
        self.assertIn("expected_failure_reason", missing, "missing_keys must include 'expected_failure_reason'")
        self.assertNotIn("test_file", missing, "test_file was present and should not be missing")

        expected_schema = res["expected_schema"]
        self.assertIn("test_file", expected_schema)
        self.assertIn("test_status", expected_schema)
        self.assertIn("expected_failure_reason", expected_schema)

        valid_payload = {
            "test_file": "tests/test_service.py",
            "test_status": "RED",
            "expected_failure_reason": "Expected error",
        }
        res_valid = lint_agent_response(role="test-builder", payload=valid_payload)
        self.assertEqual(res_valid.get("status"), "accepted")

    def test_semantic_circuit_breaker_normalized_hash(self):
        """Verify that prompts with minor differences in punctuation, timestamps, or whitespace are normalized and trip the circuit breaker after 2 repeated attempts."""
        self.assertIsNotNone(
            SemanticCircuitBreaker,
            "scripts.agent_observability.SemanticCircuitBreaker not implemented",
        )
        breaker = SemanticCircuitBreaker(db_path=self.db_path, max_consecutive_failures=2)

        prompt_1 = "Execute database schema migration now! [timestamp: 2026-10-30T10:00:00Z]   "
        prompt_2 = "execute database schema migration now . [timestamp: 2026-10-30T10:00:05Z]"
        prompt_3 = "   Execute database schema migration now...  [timestamp: 2026-10-30T10:00:10Z] "

        hash_1 = breaker.compute_normalized_hash(prompt_1)
        hash_2 = breaker.compute_normalized_hash(prompt_2)
        hash_3 = breaker.compute_normalized_hash(prompt_3)
        self.assertEqual(hash_1, hash_2, "Normalized hashes must match despite punctuation/timestamp/whitespace differences")
        self.assertEqual(hash_2, hash_3, "Normalized hashes must match across repeated variations")

        session_id = "sess-breaker-autoheal"
        res_1 = breaker.record_and_evaluate(session_id=session_id, prompt=prompt_1, success=False)
        self.assertTrue(res_1.get("allowed", False))
        self.assertFalse(res_1.get("tripped", True))

        res_2 = breaker.record_and_evaluate(session_id=session_id, prompt=prompt_2, success=False)
        self.assertTrue(res_2.get("allowed", False))
        self.assertFalse(res_2.get("tripped", True))

        res_3 = breaker.record_and_evaluate(session_id=session_id, prompt=prompt_3, success=False)
        self.assertFalse(res_3.get("allowed", True), "3rd consecutive attempt must be denied by circuit breaker")
        self.assertTrue(res_3.get("tripped", False), "Circuit breaker must indicate tripped status")
        self.assertIn("circuit breaker", str(res_3.get("reason", "")).lower())

        conn = sqlite3.connect(str(self.db_path))
        try:
            row = conn.execute(
                "SELECT normalized_hash, session_id FROM circuit_breaker_events WHERE session_id = ?;",
                (session_id,),
            ).fetchone()
            self.assertIsNotNone(row, "Tripped circuit breaker event must be recorded in circuit_breaker_events table")
            self.assertEqual(row[0], hash_1)
        finally:
            conn.close()

    def test_hitl_approval_strict_token_and_expiry(self):
        """Verify that ask_question does NOT approve arbitrary commands, that tokens require an exact hash, and that they expire after their TTL (60s)."""
        self.assertIsNotNone(
            HITLApprovalManager,
            "scripts.agent_observability.HITLApprovalManager not implemented",
        )
        hitl = HITLApprovalManager(db_path=self.db_path, default_ttl_seconds=60)

        arbitrary_cmd = "rm -rf /critical/data"
        self.assertFalse(
            hitl.is_command_approved(arbitrary_cmd, token="fake-or-missing"),
            "Arbitrary command without explicit approved grant must be rejected",
        )

        target_cmd = "gh pr merge 101 --admin"
        approval_token = hitl.grant_approval(command=target_cmd, approver="operator-hitl", ttl_seconds=60)
        self.assertTrue(approval_token, "Must return an approval token")

        different_cmd = "gh pr merge 102 --admin"
        valid, reason = hitl.validate_and_consume(command=different_cmd, token=approval_token)
        self.assertFalse(valid, "Token must NOT approve mismatched command")
        self.assertIn("hash mismatch", reason.lower())

        valid, reason = hitl.validate_and_consume(command=target_cmd, token=approval_token)
        self.assertTrue(valid, f"Token must approve exact command match: {reason}")

        valid_reused, reason_reused = hitl.validate_and_consume(command=target_cmd, token=approval_token)
        self.assertFalse(valid_reused, "Approval token cannot be reused (replay attack prevention)")
        self.assertIn("consumed", reason_reused.lower())

        expired_token = hitl.grant_approval(
            command="systemctl restart agent",
            approver="operator-hitl",
            ttl_seconds=60,
            created_at=time.time() - 65,
        )
        valid_exp, reason_exp = hitl.validate_and_consume(
            command="systemctl restart agent", token=expired_token
        )
        self.assertFalse(valid_exp, "Token past 60s TTL must expire and be rejected")
        self.assertIn("expired", reason_exp.lower())

    def test_post_tool_telemetry_duration_and_capture(self):
        """Verify that tool_telemetry_gate records duration_ms > 0, exit_code, and status in harness_telemetry.db."""
        self.assertIsNotNone(
            tool_telemetry_gate,
            "scripts.agent_observability.tool_telemetry_gate not implemented",
        )
        if HarnessTelemetryManager:
            HarnessTelemetryManager(db_path=self.db_path)

        telemetry_payload = {
            "session_id": "sess-telemetry-obs-01",
            "tool_name": "run_command",
            "args": {"CommandLine": "python3 -m unittest discover"},
            "duration_ms": 145.2,
            "exit_code": 0,
            "status": "success",
        }

        res = tool_telemetry_gate(telemetry_payload, db_path=self.db_path)
        self.assertEqual(res.get("status"), "recorded", "Telemetry gate must confirm recording")

        conn = sqlite3.connect(str(self.db_path))
        conn.row_factory = sqlite3.Row
        try:
            row = conn.execute(
                "SELECT session_id, tool_name, duration_ms, exit_code, status FROM tool_executions WHERE session_id = ?;",
                ("sess-telemetry-obs-01",),
            ).fetchone()
            self.assertIsNotNone(row, "Tool execution was not captured in tool_executions table")
            self.assertEqual(row["session_id"], "sess-telemetry-obs-01")
            self.assertEqual(row["tool_name"], "run_command")
            self.assertGreater(row["duration_ms"], 0, "duration_ms must be strictly greater than 0")
            self.assertEqual(row["exit_code"], 0)
            self.assertEqual(row["status"], "success")
        finally:
            conn.close()


if __name__ == "__main__":
    unittest.main()
