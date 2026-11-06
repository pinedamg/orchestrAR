#!/usr/bin/env python3
"""
Unit tests for Dev Server Blocking, Tool Matcher Normalization, and Task Manager Circuit Breaker.
Architecture Reference: docs/contracts/agent_observability.md
"""
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
COMMAND_SAFETY_GATE = SCRIPTS_DIR / "command_safety_gate.py"
SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"


class TestToolMatcherNormalization(unittest.TestCase):
    """Validates tool matcher normalization and argument extraction across tool names and argument keys."""

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.tmp_db),
        }

    def tearDown(self):
        self.temp_dir.cleanup()

    def run_gate(self, payload: dict) -> dict:
        proc = subprocess.run(
            [sys.executable, str(COMMAND_SAFETY_GATE)],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"command_safety_gate exited {proc.returncode}: {proc.stderr}")
        return json.loads(proc.stdout.strip())

    def test_tool_name_normalization_blocks_devserver(self):
        tool_names = ["Bash", "bash", "run_command", "terminal", "execute_command"]
        for tool in tool_names:
            with self.subTest(tool=tool):
                payload = {
                    "toolCall": {
                        "name": tool,
                        "args": {"CommandLine": "vite"},
                    }
                }
                res = self.run_gate(payload)
                self.assertEqual(res["decision"], "deny", f"Tool '{tool}' failed to block dev server")

    def test_argument_extraction_keys_in_toolcall_args(self):
        arg_keys = ["CommandLine", "command", "cmd", "input"]
        for key in arg_keys:
            with self.subTest(key=key):
                payload = {
                    "toolCall": {
                        "name": "run_command",
                        "args": {key: "flutter run"},
                    }
                }
                res = self.run_gate(payload)
                self.assertEqual(res["decision"], "deny", f"Arg key '{key}' in toolCall.args failed to block")

    def test_argument_extraction_keys_in_root_args(self):
        arg_keys = ["CommandLine", "command", "cmd", "input"]
        for key in arg_keys:
            with self.subTest(key=key, scope="root_args"):
                payload = {"args": {key: "cargo watch"}}
                res = self.run_gate(payload)
                self.assertEqual(res["decision"], "deny", f"Arg key '{key}' in root args failed to block")

            with self.subTest(key=key, scope="root_payload"):
                payload = {key: "cargo watch"}
                res = self.run_gate(payload)
                self.assertEqual(res["decision"], "deny", f"Arg key '{key}' in root payload failed to block")

    def test_safe_commands_allowed_across_tools_and_keys(self):
        tools = ["Bash", "bash", "run_command", "terminal", "execute_command"]
        arg_keys = ["CommandLine", "command", "cmd", "input"]
        for tool in tools:
            for key in arg_keys:
                with self.subTest(tool=tool, key=key):
                    payload = {
                        "toolCall": {
                            "name": tool,
                            "args": {key: "git status"},
                        }
                    }
                    res = self.run_gate(payload)
                    self.assertEqual(res["decision"], "allow", f"Safe command blocked for {tool} with {key}")

    def test_non_shell_tool_not_intercepted(self):
        payload = {
            "toolCall": {
                "name": "view_file",
                "args": {"CommandLine": "vite"},
            }
        }
        res = self.run_gate(payload)
        self.assertEqual(res["decision"], "allow", "Non-shell tool should not be intercepted as dev server")


class TestForegroundDevServerBlocking(unittest.TestCase):
    """Validates foreground dev server blocking and detached/daemon bypasses."""

    FOREGROUND_COMMANDS = [
        "flutter run",
        "vite",
        "npx vite",
        "cargo watch",
        "nodemon",
        "npx nodemon",
        "flask run",
        "python3 -m flask run",
        "docker compose up",
        "docker-compose up",
        "next dev",
        "npm run dev",
        "yarn dev",
        "pnpm dev",
        "bun run dev",
    ]

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.tmp_db),
        }

    def tearDown(self):
        self.temp_dir.cleanup()

    def run_gate(self, payload: dict) -> dict:
        proc = subprocess.run(
            [sys.executable, str(COMMAND_SAFETY_GATE)],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"command_safety_gate exited {proc.returncode}: {proc.stderr}")
        return json.loads(proc.stdout.strip())

    def test_foreground_commands_blocked_synchronously(self):
        for cmd in self.FOREGROUND_COMMANDS:
            with self.subTest(cmd=cmd):
                payload = {"CommandLine": cmd}
                res = self.run_gate(payload)
                self.assertEqual(res["decision"], "deny", f"Command was not blocked: {cmd}")
                self.assertIn("reason", res)
                self.assertTrue(len(res["reason"]) > 0, f"Missing block reason for: {cmd}")

    def test_prefixed_and_env_var_dev_server_commands_blocked(self):
        prefixed = [
            "PORT=3000 vite",
            "HOST=0.0.0.0 npm run dev",
            "rtk vite",
            "sudo -A flask run",
            "nohup cargo watch",
        ]
        for cmd in prefixed:
            with self.subTest(cmd=cmd):
                res = self.run_gate({"CommandLine": cmd})
                self.assertEqual(res["decision"], "deny", f"Prefixed command not blocked: {cmd}")

    def test_detached_background_operator_allowed(self):
        detached_cmds = [
            "flutter run &",
            "vite &",
            "npx vite &",
            "cargo watch &",
            "nodemon &",
            "flask run &",
            "python3 -m flask run &",
            "docker compose up &",
            "docker-compose up &",
            "next dev &",
            "npm run dev &",
            "yarn dev &",
            "pnpm dev &",
            "bun run dev &",
            "npm run dev & echo started",
        ]
        for cmd in detached_cmds:
            with self.subTest(cmd=cmd):
                res = self.run_gate({"CommandLine": cmd})
                self.assertEqual(res["decision"], "allow", f"Background command with '&' was denied: {cmd}")

    def test_and_operator_is_not_detached_and_blocked(self):
        res = self.run_gate({"CommandLine": "vite && ls"})
        self.assertEqual(res["decision"], "deny", "Command with '&&' should not be considered detached")

    def test_docker_detached_flags_allowed(self):
        docker_detached = [
            "docker compose up -d",
            "docker-compose up -d",
            "docker compose up --detach",
            "docker-compose up --detach",
            "docker compose up -d --build",
            "docker compose up -d app",
        ]
        for cmd in docker_detached:
            with self.subTest(cmd=cmd):
                res = self.run_gate({"CommandLine": cmd})
                self.assertEqual(res["decision"], "allow", f"Docker detached command denied: {cmd}")

    def test_is_daemon_invocations_allowed(self):
        test_cases = [
            {"CommandLine": "vite", "IsDaemon": True},
            {"CommandLine": "flutter run", "is_daemon": True},
            {"toolCall": {"name": "run_command", "args": {"CommandLine": "cargo watch", "IsDaemon": True}}},
            {"toolCall": {"name": "Bash", "args": {"command": "nodemon", "is_daemon": True}}},
            {"toolCall": {"name": "terminal", "args": {"input": "docker compose up", "IsDaemon": True}}},
            {"toolCall": {"name": "execute_command", "args": {"cmd": "bun run dev", "is_daemon": True}}},
        ]
        for payload in test_cases:
            with self.subTest(payload=payload):
                res = self.run_gate(payload)
                self.assertEqual(res["decision"], "allow", f"IsDaemon invocation was denied: {payload}")


class TestTaskManagerCircuitBreaker(unittest.TestCase):
    """Validates manage_task polling circuit breaker in subagent_lifecycle_gate.py."""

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

    def run_gate(self, payload: dict, flag: str = "--pre-tool-check") -> dict:
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), flag],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"subagent_lifecycle_gate exited {proc.returncode}: {proc.stderr}")
        return json.loads(proc.stdout.strip())

    def _make_payload(self, action: str, task_id: str, conv_id: str = "conv-breaker-1", **extra) -> dict:
        args = {"Action": action, "TaskId": task_id, **extra}
        return {
            "conversationId": conv_id,
            "toolCall": {
                "name": "manage_task",
                "args": args,
            },
        }

    def test_status_polling_circuit_breaker_trips_on_fourth_call(self):
        task_id = "task-status-1"
        payload = self._make_payload("status", task_id)

        # First 3 calls must be allowed
        for i in range(1, 4):
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "allow", f"Status poll #{i} should be allowed")

        # 4th call must trip circuit breaker
        res4 = self.run_gate(payload)
        self.assertEqual(res4["decision"], "deny", "4th status poll within 60s must be denied by circuit breaker")
        reason = res4.get("reason", "").lower()
        self.assertTrue(
            any(k in reason for k in ["http", "curl", "probe"]),
            f"Circuit breaker reason should advise HTTP probe/curl: {reason}",
        )
        self.assertIn("kill", reason, f"Circuit breaker reason should advise task kill: {reason}")

    def test_list_polling_circuit_breaker_trips_on_fourth_call(self):
        task_id = "task-list-1"
        payload = self._make_payload("list", task_id)

        for i in range(1, 4):
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "allow", f"List poll #{i} should be allowed")

        res4 = self.run_gate(payload)
        self.assertEqual(res4["decision"], "deny", "4th list poll within 60s must be denied by circuit breaker")
        reason = res4.get("reason", "").lower()
        self.assertTrue(
            any(k in reason for k in ["http", "curl", "probe"]),
            f"Circuit breaker reason should advise HTTP probe/curl: {reason}",
        )
        self.assertIn("kill", reason, f"Circuit breaker reason should advise task kill: {reason}")

    def test_case_insensitive_args_for_circuit_breaker(self):
        task_id = "task-case-1"
        payload = {
            "conversationId": "conv-case-1",
            "toolCall": {
                "name": "manage_task",
                "args": {"action": "status", "task_id": task_id},
            },
        }
        for i in range(1, 4):
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "allow", f"Lowercase poll #{i} should be allowed")

        res4 = self.run_gate(payload)
        self.assertEqual(res4["decision"], "deny", "4th lowercase poll must trip circuit breaker")

    def test_different_task_ids_do_not_trip_each_other(self):
        payload_a = self._make_payload("status", "task-alpha")
        payload_b = self._make_payload("status", "task-bravo")
        payload_c = self._make_payload("status", "task-charlie")

        # 3 polls on task-alpha -> all allowed
        for _ in range(3):
            self.assertEqual(self.run_gate(payload_a)["decision"], "allow")

        # 3 polls on task-bravo -> all allowed
        for _ in range(3):
            self.assertEqual(self.run_gate(payload_b)["decision"], "allow")

        # 4th poll on task-alpha trips
        self.assertEqual(self.run_gate(payload_a)["decision"], "deny")

        # 4th poll on task-bravo trips
        self.assertEqual(self.run_gate(payload_b)["decision"], "deny")

        # 1st poll on task-charlie is still allowed
        self.assertEqual(self.run_gate(payload_c)["decision"], "allow")

    def test_non_polling_actions_do_not_trip_circuit_breaker(self):
        task_id = "task-nonpoll-1"
        status_payload = self._make_payload("status", task_id)

        # 3 status polls allowed
        for _ in range(3):
            self.assertEqual(self.run_gate(status_payload)["decision"], "allow")

        # 'kill' action should be allowed and not trip circuit breaker
        kill_payload = self._make_payload("kill", task_id)
        self.assertEqual(self.run_gate(kill_payload)["decision"], "allow")

        # 'send_input' action should be allowed and not trip circuit breaker
        input_payload = self._make_payload("send_input", task_id, Input="stop\n")
        self.assertEqual(self.run_gate(input_payload)["decision"], "allow")

        # Multiple kill calls remain allowed
        for _ in range(5):
            self.assertEqual(self.run_gate(kill_payload)["decision"], "allow")


if __name__ == "__main__":
    unittest.main()
