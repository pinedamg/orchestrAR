#!/usr/bin/env python3
"""
Unit tests for RTK host-aware command rewriting, WaitMsBeforeAsync optimization,
and context-aware manage_task(status/list) polling governance.
"""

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

COMMAND_SAFETY_GATE = SCRIPTS_DIR / "command_safety_gate.py"
SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"


class TestRtkAndSmartTaskPolicy(unittest.TestCase):
    """Validates RTK rewrite integration and finite vs daemon task poll governance."""

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.tmp_db),
            "SUBAGENT_STATE_FILE": str(self.state_file),
        }

    def tearDown(self):
        self.temp_dir.cleanup()

    def run_cmd_gate(self, payload: dict, extra_env: dict | None = None) -> dict:
        env = {**self.env, **(extra_env or {})}
        proc = subprocess.run(
            [sys.executable, str(COMMAND_SAFETY_GATE)],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"command_safety_gate failed: {proc.stderr}")
        return json.loads(proc.stdout.strip())

    def run_lifecycle_gate(self, payload: dict) -> dict:
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), "--pre-tool-check"],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"subagent_lifecycle_gate failed: {proc.stderr}")
        return json.loads(proc.stdout.strip())

    def test_rtk_host_rewrite_and_wait_ms_upgrade_for_finite_commands(self):
        bin_dir = Path(self.temp_dir.name) / "bin"
        bin_dir.mkdir(parents=True, exist_ok=True)
        mock_rtk = bin_dir / "rtk"
        mock_rtk.write_text(
            "#!/bin/sh\n"
            'if [ "$1" = "rewrite" ] && [ "$2" = "cd client && npm run lint" ]; then\n'
            "    printf '%s\\n' 'cd client && rtk lint'\n"
            "    exit 0\n"
            "fi\n"
            "exit 1\n",
            encoding="utf-8",
        )
        mock_rtk.chmod(0o755)

        payload = {
            "conversationId": "conv-rtk-1",
            "toolCall": {
                "name": "run_command",
                "args": {
                    "CommandLine": "cd client && npm run lint",
                    "WaitMsBeforeAsync": 5000,
                    "IsDaemon": False,
                },
            },
        }
        res = self.run_cmd_gate(
            payload,
            extra_env={
                "PATH": f"{bin_dir}:{os.environ.get('PATH', '')}",
                "DISABLE_RTK_REWRITE": "0",
            },
        )
        self.assertEqual(res["decision"], "allow")
        overwrite = res.get("overwrite", {})
        self.assertEqual(overwrite.get("CommandLine"), "cd client && rtk lint")
        self.assertEqual(overwrite.get("WaitMsBeforeAsync"), 10000)

    def test_rtk_disabled_or_missing_graceful_fallback(self):
        payload = {
            "conversationId": "conv-rtk-disabled",
            "toolCall": {
                "name": "run_command",
                "args": {"CommandLine": "git status -s"},
            },
        }
        res = self.run_cmd_gate(payload, extra_env={"DISABLE_RTK_REWRITE": "1"})
        self.assertEqual(res["decision"], "allow")
        self.assertNotIn("overwrite", res)

    def test_finite_command_blocks_first_status_poll_under_60s(self):
        conv_id = "conv-finite-poll"
        # 1. Execute finite command (IsDaemon=False)
        cmd_res = self.run_cmd_gate(
            {
                "conversationId": conv_id,
                "toolCall": {
                    "name": "run_command",
                    "args": {"CommandLine": "cd client && npm run test", "IsDaemon": False},
                },
            }
        )
        self.assertEqual(cmd_res["decision"], "allow")

        # 2. Immediate manage_task(status) within 60s must be denied on 1st attempt
        poll_res = self.run_lifecycle_gate(
            {
                "conversationId": conv_id,
                "toolCall": {
                    "name": "manage_task",
                    "args": {"Action": "status", "TaskId": f"{conv_id}/task-287"},
                },
            }
        )
        self.assertEqual(poll_res["decision"], "deny")
        self.assertIn("FINITE TASK - DO NOT POLL", poll_res.get("reason", ""))

    def test_finite_command_allows_one_diagnostic_poll_after_60s(self):
        conv_id = "conv-finite-65s"
        from harness_state import HarnessStateManager

        mgr = HarnessStateManager(self.tmp_db)
        conn = mgr.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO tool_invocations VALUES (?, ?, ?, ?, ?, ?, ?);",
                    ("inv-old-1", conv_id, "run_command", "hash123", "test", "allow", time.time() - 65.0),
                )
        finally:
            conn.close()

        task_id = f"{conv_id}/task-287"
        poll_payload = {
            "conversationId": conv_id,
            "toolCall": {"name": "manage_task", "args": {"Action": "status", "TaskId": task_id}},
        }
        # 1st poll after 60s allowed
        self.assertEqual(self.run_lifecycle_gate(poll_payload)["decision"], "allow")
        # 2nd poll in same window denied
        res2 = self.run_lifecycle_gate(poll_payload)
        self.assertEqual(res2["decision"], "deny")
        self.assertIn("FINITE TASK", res2.get("reason", ""))

    def test_daemon_command_allows_first_status_poll_and_blocks_second(self):
        conv_id = "conv-daemon-poll"
        # 1. Launch daemon (IsDaemon=True)
        cmd_res = self.run_cmd_gate(
            {
                "conversationId": conv_id,
                "toolCall": {
                    "name": "run_command",
                    "args": {"CommandLine": "npm run dev", "IsDaemon": True, "WaitMsBeforeAsync": 500},
                },
            }
        )
        self.assertEqual(cmd_res["decision"], "allow")

        poll_payload = {
            "conversationId": conv_id,
            "toolCall": {
                "name": "manage_task",
                "args": {"Action": "status", "TaskId": f"{conv_id}/task-10"},
            },
        }
        # 1st poll allowed immediately to check startup logs/port
        self.assertEqual(self.run_lifecycle_gate(poll_payload)["decision"], "allow")
        # 2nd consecutive poll blocked
        res2 = self.run_lifecycle_gate(poll_payload)
        self.assertEqual(res2["decision"], "deny")
        self.assertIn("DAEMON TASK", res2.get("reason", ""))


if __name__ == "__main__":
    unittest.main()
