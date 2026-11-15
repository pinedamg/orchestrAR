#!/usr/bin/env python3
"""Tests for HITL prompt-and-approve mechanism in command_safety_gate and harness_state."""

import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for d in (REPO_ROOT, SCRIPTS_DIR):
    if str(d) not in sys.path:
        sys.path.insert(0, str(d))

from harness_state import HarnessStateManager

COMMAND_SAFETY_GATE = SCRIPTS_DIR / "command_safety_gate.py"
SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"


class TestCommandSafetyHITL(unittest.TestCase):
    def setUp(self):
        self.tmp_dir = tempfile.TemporaryDirectory()
        self.db_path = Path(self.tmp_dir.name) / "test_harness.db"
        self.telem_path = Path(self.tmp_dir.name) / "test_telemetry.db"
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.db_path),
            "HARNESS_TELEMETRY_DB": str(self.telem_path),
        }

    def tearDown(self):
        self.tmp_dir.cleanup()

    def run_cmd_gate(self, payload: dict) -> dict:
        proc = subprocess.run(
            [sys.executable, str(COMMAND_SAFETY_GATE)],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(
            proc.returncode, 0, f"command_safety_gate stderr: {proc.stderr}"
        )
        return json.loads(proc.stdout.strip())

    def run_lifecycle_gate(self, flag: str, payload: dict) -> dict:
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), flag],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(
            proc.returncode, 0, f"subagent_lifecycle_gate stderr: {proc.stderr}"
        )
        return json.loads(proc.stdout.strip())

    def test_reactive_hitl_git_push_main_unblocks_after_ask_question(self):
        conv_id = "sess-reactive"
        push_payload = {
            "conversationId": conv_id,
            "callerRole": "orchestrar",
            "CommandLine": "git push origin main",
        }
        res1 = self.run_cmd_gate(push_payload)
        self.assertEqual(res1.get("decision"), "deny")
        self.assertIn("HITL REQUIRED", res1.get("reason", ""))

        pause_payload = {
            "conversationId": conv_id,
            "callerRole": "orchestrar",
            "toolCall": {"name": "ask_question"},
        }
        res2 = self.run_lifecycle_gate("--hitl-pause", pause_payload)
        self.assertEqual(res2.get("decision"), "allow")

        res3 = self.run_cmd_gate(push_payload)
        self.assertEqual(res3.get("decision"), "allow")

    def test_proactive_ask_question_unblocks_subsequent_git_push(self):
        conv_id = "sess-proactive"
        pause_payload = {
            "conversationId": conv_id,
            "callerRole": "orchestrar",
            "toolCall": {"name": "ask_question"},
        }
        res1 = self.run_lifecycle_gate("--hitl-pause", pause_payload)
        self.assertEqual(res1.get("decision"), "allow")

        push_payload = {
            "conversationId": conv_id,
            "callerRole": "orchestrar",
            "CommandLine": "git push origin main",
        }
        res2 = self.run_cmd_gate(push_payload)
        self.assertEqual(res2.get("decision"), "allow")

    def test_subagent_blocked_from_git_push_main_even_with_approval(self):
        conv_id = "sess-subagent"
        pause_payload = {
            "conversationId": conv_id,
            "callerRole": "orchestrar",
            "toolCall": {"name": "ask_question"},
        }
        res_pause = self.run_lifecycle_gate("--hitl-pause", pause_payload)
        self.assertEqual(res_pause.get("decision"), "allow")

        subagent_payload = {
            "conversationId": conv_id,
            "callerRole": "modular-coder",
            "sourceMetadata": {"parentConversationId": "parent-1"},
            "CommandLine": "git push origin main",
        }
        res_push = self.run_cmd_gate(subagent_payload)
        self.assertEqual(res_push.get("decision"), "deny")
        reason = res_push.get("reason", "")
        self.assertIn("Subagent", reason)
        self.assertTrue(
            "cannot execute irreversible command" in reason or "Escalate" in reason,
            f"Expected irreversible command error or Escalate notice in reason: {reason}",
        )

    def test_harness_state_check_hitl_approval_session_and_expiry(self):
        mgr = HarnessStateManager(self.db_path)
        tok = mgr.grant_hitl_approval("session:sess-1", approved_by="ask_question")
        self.assertTrue(tok.startswith("hitl-"))
        self.assertTrue(mgr.check_hitl_approval("any_hash", session_id="sess-1"))
        self.assertFalse(mgr.check_hitl_approval("any_hash", session_id="sess-1"))

        # Expired token in past
        now = time.time()
        conn = mgr.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO hitl_approvals (token, command_hash, approved_by, approver, created_at, expires_at, consumed_at) "
                    "VALUES (?, ?, ?, ?, ?, ?, NULL);",
                    (
                        "hitl-expired-tok",
                        "session:sess-expired",
                        "user",
                        "user",
                        now - 20.0,
                        now - 5.0,
                    ),
                )
        finally:
            conn.close()
        self.assertFalse(mgr.check_hitl_approval("any_hash", session_id="sess-expired"))


if __name__ == "__main__":
    unittest.main()
