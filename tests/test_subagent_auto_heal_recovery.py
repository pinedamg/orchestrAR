#!/usr/bin/env python3
"""Unit tests for subagent auto-heal recovery, DAG gate enforcement, and lock expiry (2026 Edition)."""
import inspect
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import MagicMock

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.append(str(SCRIPTS_DIR))
SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"


class TestSubagentAutoHealRecovery(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"
        os.environ["HARNESS_STATE_DB"] = str(self.tmp_db)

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
        env = {**os.environ, "SUBAGENT_STATE_FILE": str(self.state_file), "HARNESS_STATE_DB": str(self.tmp_db)}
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

    # 1. ALLOWED_SPAWNS['code-engineer'] contains 'health-auditor'
    def test_code_engineer_allowed_spawns_contains_health_auditor(self):
        from subagent_contracts import ALLOWED_SPAWNS
        self.assertIn("health-auditor", ALLOWED_SPAWNS.get("code-engineer", set()))

    # 2. Non-root callers denied spawning qa-auditor with exact DAG topology guidance
    def test_pre_tool_spawn_denies_qa_auditor_from_non_root_callers(self):
        for caller in ["code-engineer", "tech-architect"]:
            payload = {
                "conversationId": f"test-conv-{caller}",
                "callerRole": caller,
                "toolCall": {
                    "name": "invoke_subagent",
                    "args": {"Subagents": [{"TypeName": "qa-auditor", "Prompt": "Run full regression and coverage audit."}]}
                }
            }
            res = self.run_gate("--pre-tool-spawn", payload)
            self.assertEqual(res.get("decision"), "deny")
            expected_reason = (
                f"🛡️ HARNESS DAG TOPOLOGY GATE: Role '{caller}' is not allowed to spawn 'qa-auditor' directly. "
                "Yield control back to L0 (orchestrar) to dispatch qa-auditor."
            )
            self.assertEqual(res.get("reason"), expected_reason)

    # 3. LOCK_EXPIRY_SECONDS equals 120.0
    def test_lock_expiry_seconds_equals_120(self):
        from subagent_lifecycle_helpers import LOCK_EXPIRY_SECONDS
        self.assertEqual(LOCK_EXPIRY_SECONDS, 120.0)

    # 4. prune_stale_entries default max_age=120.0 and harness_state_mgr sync
    def test_prune_stale_entries_default_max_age_and_harness_state_sync(self):
        from subagent_contracts import prune_stale_entries
        sig = inspect.signature(prune_stale_entries)
        self.assertEqual(sig.parameters["max_age"].default, 120.0)

        now = time.time()
        state = {"fresh-sub": {"timestamp": now - 30.0}, "stale-sub": {"timestamp": now - 130.0}}
        pruned_default = prune_stale_entries(state)
        self.assertIn("fresh-sub", pruned_default)
        self.assertNotIn("stale-sub", pruned_default)

        mock_mgr = MagicMock()
        state_sync = {
            "active-lock": {"timestamp": now - 20.0},
            "zombie-lock-1": {"timestamp": now - 140.0},
            "zombie-lock-2": {"timestamp": now - 200.0},
        }
        pruned_synced = prune_stale_entries(state_sync, harness_state_mgr=mock_mgr)
        self.assertIn("active-lock", pruned_synced)
        self.assertNotIn("zombie-lock-1", pruned_synced)
        self.assertNotIn("zombie-lock-2", pruned_synced)
        mock_mgr.clear_subagent_lock.assert_any_call("zombie-lock-1")
        mock_mgr.clear_subagent_lock.assert_any_call("zombie-lock-2")
        self.assertEqual(mock_mgr.clear_subagent_lock.call_count, 2)

    # 5. In --pre-tool-check: auto-recovery on inactivity >120s and cascade prevention
    def test_pre_tool_check_auto_recovers_expired_inactivity(self):
        from harness_state import HarnessStateManager
        mgr = HarnessStateManager(self.tmp_db)
        conv_id = "zombie-worker-expired"
        now = time.time()
        initial_ts = now - 150.0

        self.set_state({
            conv_id: {
                "role": "code-engineer",
                "status": "pending",
                "active_count": 1,
                "must_terminate": True,
                "timestamp": initial_ts,
            }
        })
        mgr.set_subagent_lock(conv_id, role="code-engineer", ttl_seconds=120.0, metadata={"status": "pending", "active_count": 1})

        payload = {"conversationId": conv_id, "toolCall": {"name": "run_command", "args": {"CommandLine": "ls -la"}}}
        res = self.run_gate("--pre-tool-check", payload)
        self.assertEqual(res.get("decision"), "allow")

        state = self.get_state()
        if conv_id in state:
            self.assertEqual(state[conv_id].get("active_count", 0), 0)
            self.assertFalse(state[conv_id].get("must_terminate", False))

        active_locks = mgr.get_active_locks()
        self.assertNotIn(conv_id, active_locks, "Expired subagent lock must be cleared from SQLite state")

    def test_pre_tool_check_does_not_refresh_expired_parent(self):
        now = time.time()
        parent_conv, sub_conv = "parent-expired", "sub-active"
        parent_initial_ts = now - 150.0

        self.set_state({
            parent_conv: {
                "role": "code-engineer",
                "status": "pending",
                "active_count": 1,
                "must_terminate": False,
                "timestamp": parent_initial_ts,
            },
            sub_conv: {
                "role": "modular-coder",
                "status": "running",
                "active_count": 0,
                "must_terminate": False,
                "timestamp": now - 10.0,
            }
        })

        payload = {
            "conversationId": sub_conv,
            "toolCall": {"name": "run_command", "args": {"CommandLine": "npm test"}},
            "sourceMetadata": {"parentConversationId": parent_conv}
        }
        res = self.run_gate("--pre-tool-check", payload)
        self.assertEqual(res.get("decision"), "allow")

        state = self.get_state()
        if parent_conv in state:
            self.assertLessEqual(state[parent_conv]["timestamp"], parent_initial_ts + 1.0)

    def test_pre_tool_check_does_not_refresh_parent_with_zero_active_count(self):
        now = time.time()
        parent_conv, sub_conv = "parent-inactive-count", "sub-active-2"
        parent_initial_ts = now - 40.0

        self.set_state({
            parent_conv: {
                "role": "code-engineer",
                "status": "completed",
                "active_count": 0,
                "must_terminate": False,
                "timestamp": parent_initial_ts,
            },
            sub_conv: {
                "role": "modular-coder",
                "status": "running",
                "active_count": 0,
                "must_terminate": False,
                "timestamp": now - 10.0,
            }
        })

        payload = {
            "conversationId": sub_conv,
            "toolCall": {"name": "run_command", "args": {"CommandLine": "npm test"}},
            "sourceMetadata": {"parentConversationId": parent_conv}
        }
        res = self.run_gate("--pre-tool-check", payload)
        self.assertEqual(res.get("decision"), "allow")

        state = self.get_state()
        if parent_conv in state:
            self.assertLessEqual(state[parent_conv]["timestamp"], parent_initial_ts + 1.0)


if __name__ == "__main__":
    unittest.main()
