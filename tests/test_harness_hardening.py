#!/usr/bin/env python3
"""Comprehensive test suite for Deterministic Harness Hardening & Governance Refactor (TDD RED Phase)."""
import hashlib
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
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from scripts.harness_state import HarnessStateManager

SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"
COMMAND_SAFETY_GATE = SCRIPTS_DIR / "command_safety_gate.py"
HARNESS_STATE_CLI = SCRIPTS_DIR / "harness_state.py"


class TestHarnessHardening(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.db_path = Path(self.temp_dir.name) / "test_harness.db"
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.db_path),
            "SUBAGENT_STATE_FILE": str(self.state_file),
        }
        self.mgr = HarnessStateManager(db_path=self.db_path)

    def tearDown(self):
        self.temp_dir.cleanup()

    def set_state(self, state_dict: dict):
        self.state_file.parent.mkdir(parents=True, exist_ok=True)
        self.state_file.write_text(json.dumps(state_dict), encoding="utf-8")

    def get_state(self) -> dict:
        if self.state_file.exists() and self.state_file.stat().st_size > 0:
            return json.loads(self.state_file.read_text(encoding="utf-8"))
        return {}

    def run_lifecycle_gate(self, flag: str, stdin_data: dict | str = "{}", extra_args: list[str] | None = None) -> dict:
        cmd = [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), flag]
        if extra_args:
            cmd.extend(extra_args)
        stdin_str = json.dumps(stdin_data) if isinstance(stdin_data, dict) else stdin_data
        proc = subprocess.run(cmd, input=stdin_str, capture_output=True, text=True, env=self.env, check=False)
        self.assertEqual(proc.returncode, 0, f"Lifecycle gate failed: {proc.stderr}")
        return json.loads(proc.stdout.strip()) if proc.stdout.strip() else {}

    def run_command_safety_gate(self, stdin_data: dict | str) -> dict:
        stdin_str = json.dumps(stdin_data) if isinstance(stdin_data, dict) else stdin_data
        proc = subprocess.run([sys.executable, str(COMMAND_SAFETY_GATE)], input=stdin_str, capture_output=True, text=True, env=self.env, check=False)
        self.assertEqual(proc.returncode, 0, f"Command safety gate failed: {proc.stderr}")
        return json.loads(proc.stdout.strip()) if proc.stdout.strip() else {}

    def run_harness_state_cli(self, args: list[str]) -> subprocess.CompletedProcess:
        cmd = [sys.executable, str(HARNESS_STATE_CLI)] + args
        return subprocess.run(cmd, capture_output=True, text=True, env=self.env, check=False)

    def test_hitl_decoupling_does_not_approve_commands(self):
        """Simulate handle_hitl_pause (--hitl-pause). Verify lock status is waiting_hitl, but 0 commands approved."""
        conv_id = "conv-decouple-test"
        cmd_hash = "1122334455667788"

        self.mgr.record_tool_invocation(
            session_id=conv_id, tool_name="run_command", args_hash=cmd_hash, risk_tier="hitl", decision="deny"
        )
        self.set_state({
            conv_id: {"role": "modular-coder", "status": "pending", "active_count": 1, "must_terminate": True, "timestamp": time.time()}
        })

        payload = {"conversationId": conv_id, "callerRole": "orchestrar"}
        res = self.run_lifecycle_gate("--hitl-pause", payload)
        self.assertEqual(res.get("decision"), "allow")

        state = self.get_state()
        self.assertEqual(state.get(conv_id, {}).get("status"), "waiting_hitl")

        conn = self.mgr.get_connection()
        try:
            row = conn.execute("SELECT COUNT(*) FROM hitl_approvals WHERE command_hash = ? AND consumed_at IS NULL;", (cmd_hash,)).fetchone()
            unconsumed_grants = row[0] if row else 0
        finally:
            conn.close()

        self.assertEqual(unconsumed_grants, 0, "Decoupled HITL pause must NOT approve pending commands implicitly into hitl_approvals")

    def test_explicit_hitl_grant_hash_and_session(self):
        """Verify harness_state.py and subagent_lifecycle_gate.py --hitl-grant with hash and session."""
        # 1. 16-char hex hash explicit grant via harness_state.py
        target_cmd = "gh pr merge 101"
        cmd_hash = hashlib.sha256(target_cmd.encode("utf-8")).hexdigest()[:16]

        proc_hash = self.run_harness_state_cli(["--hitl-grant", cmd_hash])
        self.assertEqual(proc_hash.returncode, 0, f"--hitl-grant hash failed: {proc_hash.stderr}")

        conn = self.mgr.get_connection()
        try:
            row = conn.execute("SELECT token FROM hitl_approvals WHERE command_hash = ? AND consumed_at IS NULL;", (cmd_hash,)).fetchone()
            self.assertIsNotNone(row, "Single-use approval token was not inserted for command hash")
        finally:
            conn.close()

        # Command safety gate consumes token on 1st execution
        res1 = self.run_command_safety_gate({"CommandLine": target_cmd, "conversationId": "sess-hash"})
        self.assertEqual(res1.get("decision"), "allow", f"First execution with grant should allow: {res1}")

        # 2nd execution without new grant must be denied
        res2 = self.run_command_safety_gate({"CommandLine": target_cmd, "conversationId": "sess-hash"})
        self.assertEqual(res2.get("decision"), "deny", f"Second execution without grant should deny: {res2}")

        # 2. session_id grant via subagent_lifecycle_gate.py
        session_id = "session-grant-target"
        session_cmd = "git push origin main"
        session_cmd_hash = hashlib.sha256(session_cmd.encode("utf-8")).hexdigest()[:16]

        self.mgr.record_tool_invocation(
            session_id=session_id, tool_name="run_command", args_hash=session_cmd_hash, risk_tier="hitl", decision="deny"
        )

        proc_sess = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), "--hitl-grant", session_id],
            capture_output=True, text=True, env=self.env, check=False,
        )
        self.assertEqual(proc_sess.returncode, 0, f"--hitl-grant session failed: {proc_sess.stderr}")

        conn = self.mgr.get_connection()
        try:
            row_sess = conn.execute(
                "SELECT token FROM hitl_approvals WHERE command_hash = ? AND consumed_at IS NULL;", (session_cmd_hash,)
            ).fetchone()
            self.assertIsNotNone(row_sess, "Single-use approval token was not granted for session's denied command")
        finally:
            conn.close()

        # Consumed on first execution
        res_s1 = self.run_command_safety_gate({"CommandLine": session_cmd, "conversationId": session_id})
        self.assertEqual(res_s1.get("decision"), "allow", f"First session run should allow: {res_s1}")

        # Denied on second execution
        res_s2 = self.run_command_safety_gate({"CommandLine": session_cmd, "conversationId": session_id})
        self.assertEqual(res_s2.get("decision"), "deny", f"Second session run should deny: {res_s2}")

    def test_subagent_spawn_circuit_breaker(self):
        """Simulate handle_spawn (--pre-tool-spawn) with identical role and prompt 3 times within 300s."""
        payload = {
            "conversationId": "conv-circuit-breaker",
            "callerRole": "code-engineer",
            "toolCall": {
                "name": "invoke_subagent",
                "args": {
                    "Subagents": [{
                        "TypeName": "test-builder",
                        "Prompt": "Implement failing tests for deterministic harness hardening refactor specification.",
                    }]
                },
            },
        }

        # 1st and 2nd spawn allowed
        res1 = self.run_lifecycle_gate("--pre-tool-spawn", payload)
        self.assertEqual(res1.get("decision"), "allow")
        res2 = self.run_lifecycle_gate("--pre-tool-spawn", payload)
        self.assertEqual(res2.get("decision"), "allow")

        # 3rd spawn denied by circuit breaker
        res3 = self.run_lifecycle_gate("--pre-tool-spawn", payload)
        self.assertEqual(res3.get("decision"), "deny")
        reason = res3.get("reason", "")
        self.assertIn("🛡️ HARNESS CIRCUIT BREAKER: Subagent", reason)
        self.assertIn("spawned >= 3 times", reason)

    def test_asymmetric_leaf_envelope_strict_types(self):
        """Simulate handle_subagent_finish (--subagent-finish) for modular-coder with invalid vs valid types."""
        parent_id = "parent-envelope-check"
        subagent_id = "subagent-modular-coder"

        self.set_state({
            parent_id: {"role": "modular-coder", "status": "pending", "active_count": 1, "must_terminate": True, "timestamp": time.time()}
        })

        # Invalid type: files_modified is a string instead of a list
        invalid_payload = {
            "conversationId": subagent_id,
            "callerRole": "modular-coder",
            "subagentRole": "modular-coder",
            "sourceMetadata": {"parentConversationId": parent_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": parent_id,
                    "Message": json.dumps({
                        "test_status": "RED",
                        "files_modified": "not_a_list.py",
                        "files_created": [],
                        "line_counts": {"test.py": 10},
                    }),
                },
            },
        }
        res_invalid = self.run_lifecycle_gate("--subagent-finish", invalid_payload)
        self.assertEqual(res_invalid.get("decision"), "deny")

        # Valid envelope with strictly checked types
        valid_payload = {
            "conversationId": subagent_id,
            "callerRole": "modular-coder",
            "subagentRole": "modular-coder",
            "sourceMetadata": {"parentConversationId": parent_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": parent_id,
                    "Message": json.dumps({
                        "test_status": "RED",
                        "files_modified": ["src/main.py"],
                        "files_created": [],
                        "line_counts": {"src/main.py": 10},
                    }),
                },
            },
        }
        res_valid = self.run_lifecycle_gate("--subagent-finish", valid_payload)
        self.assertEqual(res_valid.get("decision"), "allow")

    def test_escalation_and_error_envelopes(self):
        """Verify escalation envelope constraints and error envelope releases."""
        parent_id = "parent-esc-err-check"
        subagent_id = "subagent-worker"

        self.set_state({
            parent_id: {"role": "modular-coder", "status": "pending", "active_count": 1, "must_terminate": True, "timestamp": time.time()}
        })

        # 1. Invalid escalation: question too short (< 10 chars)
        invalid_esc_payload_1 = {
            "conversationId": subagent_id,
            "subagentRole": "modular-coder",
            "sourceMetadata": {"parentConversationId": parent_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": parent_id,
                    "Message": json.dumps({
                        "status": "escalation_required", "question": "Too short", "options": ["Option A", "Option B"],
                    }),
                },
            },
        }
        res_esc_1 = self.run_lifecycle_gate("--subagent-finish", invalid_esc_payload_1)
        self.assertEqual(res_esc_1.get("decision"), "deny")

        # 2. Invalid escalation: options < 2 items
        invalid_esc_payload_2 = {
            "conversationId": subagent_id,
            "subagentRole": "modular-coder",
            "sourceMetadata": {"parentConversationId": parent_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": parent_id,
                    "Message": json.dumps({
                        "status": "escalation_required",
                        "question": "Which database engine should be used for auditing?",
                        "options": ["Single Option Only"],
                    }),
                },
            },
        }
        res_esc_2 = self.run_lifecycle_gate("--subagent-finish", invalid_esc_payload_2)
        self.assertEqual(res_esc_2.get("decision"), "deny")

        # 3. Valid escalation envelope: allowed and transitions lock to waiting_hitl
        valid_esc_payload = {
            "conversationId": subagent_id,
            "subagentRole": "modular-coder",
            "sourceMetadata": {"parentConversationId": parent_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": parent_id,
                    "Message": json.dumps({
                        "status": "escalation_required",
                        "question": "Need decision on DB vs cache layer",
                        "options": ["Option A", "Option B"],
                    }),
                },
            },
        }
        res_esc_valid = self.run_lifecycle_gate("--subagent-finish", valid_esc_payload)
        self.assertEqual(res_esc_valid.get("decision"), "allow")
        state_after_esc = self.get_state()
        self.assertEqual(state_after_esc.get(parent_id, {}).get("status"), "waiting_hitl")

        # 4. Valid error envelope: allowed and releases lock (active_count=0, must_terminate=False)
        self.set_state({
            parent_id: {"role": "modular-coder", "status": "pending", "active_count": 1, "must_terminate": True, "timestamp": time.time()}
        })
        error_payload = {
            "conversationId": subagent_id,
            "subagentRole": "modular-coder",
            "sourceMetadata": {"parentConversationId": parent_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": parent_id,
                    "Message": json.dumps({
                        "status": "error", "error": "Docker daemon unavailable", "reason": "Connection refused on socket",
                    }),
                },
            },
        }
        res_error = self.run_lifecycle_gate("--subagent-finish", error_payload)
        self.assertEqual(res_error.get("decision"), "allow")
        state_after_err = self.get_state()
        entry = state_after_err.get(parent_id, {})
        self.assertEqual(entry.get("active_count", 0), 0)
        self.assertFalse(entry.get("must_terminate", False))


if __name__ == "__main__":
    unittest.main()
