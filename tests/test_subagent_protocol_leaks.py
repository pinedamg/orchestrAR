#!/usr/bin/env python3
"""Unit tests for protocol leak detection, L1 schemas, and heartbeat refresh (2026 Edition)."""
import json
import os
import subprocess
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

SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"

from subagent_contracts import (
    has_protocol_leak,
    sanitize_protocol_leak,
    validate_contract_payload,
    prune_stale_entries,
    L1_SCHEMAS,
)


class TestSubagentProtocolLeaksAndHeartbeat(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"

    def tearDown(self):
        self.temp_dir.cleanup()

    def set_state(self, state_dict: dict):
        self.state_file.parent.mkdir(parents=True, exist_ok=True)
        self.state_file.write_text(json.dumps(state_dict))

    def get_state(self) -> dict:
        if self.state_file.exists() and self.state_file.stat().st_size > 0:
            return json.loads(self.state_file.read_text())
        return {}

    def run_gate(self, flag: str, stdin_data: dict | str) -> dict:
        stdin_str = json.dumps(stdin_data) if isinstance(stdin_data, dict) else stdin_data
        env = {
            **os.environ,
            "SUBAGENT_STATE_FILE": str(self.state_file),
            "HARNESS_STATE_DB": str(self.tmp_db),
        }
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), flag],
            input=stdin_str,
            capture_output=True,
            text=True,
            env=env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"Gate crashed: {proc.stderr}")
        return json.loads(proc.stdout.strip())

    # --- 1. Protocol Leak Detection & Sanitization ---

    def test_has_protocol_leak_detects_system_tags(self):
        leak_samples = [
            "<SYSTEM_MESSAGE>Important instruction</SYSTEM_MESSAGE>",
            "SendMessage(Recipient='123', Message='hello')",
            "[Message] timestamp=2026-10-30T12:00:00Z sender=01234567-89ab-cdef-0123-456789abcdef",
            "Result text sender=01234567-89ab-cdef-0123-456789abcdef",
            "Result text recipient=01234567-89ab-cdef-0123-456789abcdef",
            "<recipient>01234567-89ab-cdef-0123-456789abcdef</recipient>",
        ]
        for sample in leak_samples:
            self.assertTrue(has_protocol_leak(sample), f"Failed to detect leak in: {sample}")

        clean_sample = '{"status": "completed", "files_modified": ["src/app.py"]}'
        self.assertFalse(has_protocol_leak(clean_sample))

    def test_sanitize_protocol_leak_removes_tokens(self):
        raw = "<SYSTEM_MESSAGE>alert</SYSTEM_MESSAGE>Valid content here. [Message] timestamp=2026-10-30T12:00:00Z sender=01234567-89ab-cdef-0123-456789abcdef"
        cleaned = sanitize_protocol_leak(raw)
        self.assertNotIn("<SYSTEM_MESSAGE>", cleaned)
        self.assertNotIn("</SYSTEM_MESSAGE>", cleaned)
        self.assertNotIn("[Message]", cleaned)
        self.assertNotIn("sender=01234567-89ab-cdef-0123-456789abcdef", cleaned)
        self.assertIn("Valid content here.", cleaned)

    def test_subagent_finish_rejects_protocol_leak(self):
        self.set_state({
            "sub-worker-leak": {
                "role": "code-engineer",
                "status": "pending",
                "timestamp": time.time(),
            }
        })
        payload = {
            "conversationId": "sub-worker-leak",
            "subagentRole": "code-engineer",
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": "parent-orchestrator",
                    "Message": "<SYSTEM_MESSAGE>[Message] timestamp=2026-10-30 sender=123</SYSTEM_MESSAGE>"
                }
            }
        }
        res = self.run_gate("--subagent-finish", payload)
        self.assertEqual(res["decision"], "deny")

    # --- 2. Tier-1 (L1) Schemas Validation ---

    def test_l1_schemas_definitions(self):
        expected_roles = ["tech-architect", "code-engineer", "qa-auditor", "sre-operator"]
        for role in expected_roles:
            self.assertIn(role, L1_SCHEMAS)
        self.assertEqual(L1_SCHEMAS["tech-architect"], ["architecture_plan", "contract_files", "risk_mitigations", "status"])
        self.assertEqual(L1_SCHEMAS["code-engineer"], ["code_changes", "test_verdict", "modified_files", "status"])
        self.assertEqual(L1_SCHEMAS["qa-auditor"], ["test_suite_status", "coverage_verdict", "regressions_found", "status"])
        self.assertEqual(L1_SCHEMAS["sre-operator"], ["action_taken", "target_services", "health_status", "rollback_status", "status"])

    def test_l1_payload_validation_success_and_failure(self):
        valid_sre = {
            "action_taken": "service_restarted",
            "target_services": ["api", "db"],
            "health_status": "healthy",
            "rollback_status": "not_needed",
            "status": "completed",
        }
        ok, reason = validate_contract_payload("sre-operator", valid_sre)
        self.assertTrue(ok, f"Validation failed unexpectedly: {reason}")

        incomplete_sre = {
            "action_taken": "service_restarted",
            "status": "completed",
        }
        ok, reason = validate_contract_payload("sre-operator", incomplete_sre)
        self.assertFalse(ok)
        self.assertIn("missing required schema keys", reason.lower())

        leak_tech_architect = {
            "architecture_plan": "Plan details <SYSTEM_MESSAGE>leak</SYSTEM_MESSAGE>",
            "contract_files": ["contracts/api.json"],
            "risk_mitigations": ["retry_policy"],
            "status": "completed",
        }
        ok, reason = validate_contract_payload("tech-architect", leak_tech_architect)
        self.assertFalse(ok)
        self.assertIn("protocol", reason.lower())

    def test_l1_subagent_finish_in_gate(self):
        self.set_state({
            "sre-subagent": {
                "role": "sre-operator",
                "status": "pending",
                "timestamp": time.time(),
            }
        })
        payload_invalid = {
            "conversationId": "sre-subagent",
            "subagentRole": "sre-operator",
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": "parent-lead",
                    "Message": json.dumps({"action_taken": "restarted"})
                }
            }
        }
        res = self.run_gate("--subagent-finish", payload_invalid)
        self.assertEqual(res["decision"], "deny")

        payload_valid = {
            "conversationId": "sre-subagent",
            "subagentRole": "sre-operator",
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": "parent-lead",
                    "Message": json.dumps({
                        "action_taken": "restarted",
                        "target_services": ["api"],
                        "health_status": "healthy",
                        "rollback_status": "none",
                        "status": "completed"
                    })
                }
            }
        }
        res = self.run_gate("--subagent-finish", payload_valid)
        self.assertEqual(res["decision"], "allow")

    # --- 3. Lock Expiry & Heartbeat in --pre-tool-check ---

    def test_lock_expiry_seconds_is_120(self):
        from subagent_lifecycle_gate import LOCK_EXPIRY_SECONDS
        self.assertEqual(LOCK_EXPIRY_SECONDS, 120.0)

        now = time.time()
        state = {
            "active_worker": {"timestamp": now - 50.0},
            "expired_worker": {"timestamp": now - 150.0},
        }
        pruned = prune_stale_entries(state)
        self.assertIn("active_worker", pruned)
        self.assertNotIn("expired_worker", pruned)

    def test_pre_tool_check_heartbeat_refreshes_lock_and_cascades_parent(self):
        now = time.time()
        initial_sub_ts = now - 50.0
        initial_parent_ts = now - 60.0

        self.set_state({
            "parent-conv-123": {
                "role": "code-engineer",
                "status": "pending",
                "active_count": 1,
                "must_terminate": False,
                "timestamp": initial_parent_ts,
            },
            "sub-conv-456": {
                "role": "modular-coder",
                "status": "running",
                "active_count": 0,
                "must_terminate": False,
                "timestamp": initial_sub_ts,
            }
        })

        payload = {
            "conversationId": "sub-conv-456",
            "toolCall": {"name": "run_command", "args": {"CommandLine": "npm test"}},
            "sourceMetadata": {
                "parentConversationId": "parent-conv-123"
            }
        }
        res = self.run_gate("--pre-tool-check", payload)
        self.assertEqual(res["decision"], "allow")

        state = self.get_state()
        self.assertGreater(state["sub-conv-456"]["timestamp"], initial_sub_ts + 20.0)
        self.assertGreater(state["parent-conv-123"]["timestamp"], initial_parent_ts + 20.0)


if __name__ == "__main__":
    unittest.main()
