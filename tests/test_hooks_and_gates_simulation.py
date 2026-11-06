"""Deterministic in-memory mock runner for hooks and safety gates."""
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"


def run_script(script_name: str, args: list, input_data: dict, env: dict = None) -> tuple[int, dict, str]:
    target = SCRIPTS_DIR / script_name
    merged_env = os.environ.copy()
    if env:
        merged_env.update(env)

    proc = subprocess.run(
        [sys.executable, str(target)] + args,
        input=json.dumps(input_data) if input_data is not None else "",
        text=True,
        capture_output=True,
        env=merged_env,
        check=False,
    )
    stdout_trimmed = proc.stdout.strip()
    data = json.loads(stdout_trimmed) if stdout_trimmed else {}
    return proc.returncode, data, proc.stderr


class IsolatedHarnessTestCase(unittest.TestCase):
    def setUp(self):
        self.tmp_dir = tempfile.TemporaryDirectory()
        self.tmp_db = Path(self.tmp_dir.name) / "harness.db"
        self.tmp_telem = Path(self.tmp_dir.name) / "telemetry.db"
        self.tmp_lock = Path(self.tmp_dir.name) / "pending.json"
        self.env = {
            "HARNESS_STATE_DB": str(self.tmp_db),
            "HARNESS_TELEMETRY_DB": str(self.tmp_telem),
            "SUBAGENT_STATE_FILE": str(self.tmp_lock),
        }

    def tearDown(self):
        self.tmp_dir.cleanup()


class TestCommandSafetyGateSimulation(IsolatedHarnessTestCase):
    def test_blocks_destructive_rm(self):
        bad_cmds = ["rm -rf /", "rm -rf /var/log", "rm -rf *", "rm -fr ~"]
        for cmd in bad_cmds:
            payload = {"CommandLine": cmd}
            code, out, _ = run_script("command_safety_gate.py", [], payload, self.env)
            self.assertEqual(code, 0)
            self.assertEqual(out.get("decision"), "deny", f"Should deny: {cmd}")
            self.assertIn("COMMAND SAFETY GATE", out.get("reason", ""))

    def test_blocks_sudo_without_askpass(self):
        payload = {"conversationId": "test-sudo-gate", "CommandLine": "sudo systemctl restart nginx"}
        code, out, _ = run_script("command_safety_gate.py", [], payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "deny")
        self.assertTrue("-A" in out.get("reason", "") or "CIRCUIT BREAKER" in out.get("reason", ""))

    def test_allows_safe_git_and_pytest(self):
        import uuid
        safe_cmds = ["git status", "python3 -m unittest", "ls -la", "sudo -A apt update"]
        for cmd in safe_cmds:
            payload = {"conversationId": f"safe-session-{uuid.uuid4().hex[:8]}", "CommandLine": cmd}
            code, out, _ = run_script("command_safety_gate.py", [], payload, self.env)
            self.assertEqual(code, 0)
            self.assertEqual(out.get("decision"), "allow", f"Failed for safe cmd: {cmd}")


class TestAntiGodFileGateSimulation(IsolatedHarnessTestCase):
    def test_rejects_file_exceeding_400_lines(self):
        with tempfile.NamedTemporaryFile("w", suffix=".py", delete=False) as tmp:
            tmp_path = Path(tmp.name)
        try:
            big_content = "\n".join([f"x_{i} = {i}" for i in range(450)])
            payload = {
                "toolCall": {
                    "name": "write_to_file",
                    "args": {"TargetFile": str(tmp_path), "CodeContent": big_content},
                }
            }
            code, out, _ = run_script("gate_runner.py", ["--pre"], payload, self.env)
            self.assertEqual(code, 0)
            self.assertEqual(out.get("decision"), "deny")
            self.assertIn("ANTI-GOD-FILE GATE", out.get("reason", ""))
        finally:
            if tmp_path.exists():
                tmp_path.unlink()

    def test_allows_file_under_400_lines(self):
        with tempfile.NamedTemporaryFile("w", suffix=".py", delete=False) as tmp:
            tmp_path = Path(tmp.name)
        try:
            small_content = "\n".join([f"x_{i} = {i}" for i in range(150)])
            payload = {
                "toolCall": {
                    "name": "write_to_file",
                    "args": {"TargetFile": str(tmp_path), "CodeContent": small_content},
                }
            }
            code, out, _ = run_script("gate_runner.py", ["--pre"], payload, self.env)
            self.assertEqual(code, 0)
            self.assertEqual(out.get("decision"), "allow")
        finally:
            if tmp_path.exists():
                tmp_path.unlink()


class TestSubagentLifecycleGateSimulation(IsolatedHarnessTestCase):

    def test_subagent_turn_locking_lifecycle(self):
        conv_id = "test-session-123"

        # 1. Spawn subagent -> acquires lock
        spawn_payload = {
            "conversationId": conv_id,
            "callerRole": "code-engineer",
            "toolCall": {
                "name": "invoke_subagent",
                "args": {"Subagents": [{"TypeName": "modular-coder", "Role": "Coder", "Prompt": "Implement minimum modular code to satisfy tests"}]},
            },
        }
        code, out, _ = run_script("subagent_lifecycle_gate.py", ["--pre-tool-spawn"], spawn_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 2. Subsequent tool call in same turn -> denied due to lock
        check_payload = {"conversationId": conv_id}
        code, out, _ = run_script("subagent_lifecycle_gate.py", ["--pre-tool-check"], check_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "deny")
        self.assertIn("Subagent dispatched", out.get("reason", ""))

        # 3. Subagent finishes with send_message -> releases lock
        valid_coder_msg = json.dumps({
            "test_status": "PENDING",
            "files_modified": ["src/app.py"],
            "files_created": [],
            "line_counts": {"src/app.py": 50}
        })
        finish_payload = {
            "conversationId": conv_id,
            "toolCall": {"name": "send_message", "args": {"Recipient": conv_id, "Message": valid_coder_msg}},
        }
        code, out, _ = run_script("subagent_lifecycle_gate.py", ["--subagent-finish"], finish_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 4. Next tool call -> allowed
        code, out, _ = run_script("subagent_lifecycle_gate.py", ["--pre-tool-check"], check_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "allow")

    def test_role_write_gate_absolute_paths(self):
        # Product lead modifying plan with absolute path
        pl_payload = {
            "callerRole": "product-lead",
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": f"{self.tmp_dir.name}/mock-project/docs/plans/2026-10-15-test-plan.md",
                    "CodeContent": "# Test Plan\n"
                }
            }
        }
        code, out, _ = run_script("gate_runner.py", ["--pre"], pl_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "allow")

        # Schema designer modifying schema with absolute path
        sd_payload = {
            "callerRole": "schema-designer",
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": f"{self.tmp_dir.name}/mock-project/docs/schema.dbml",
                    "CodeContent": "Table users {}\n"
                }
            }
        }
        code, out, _ = run_script("gate_runner.py", ["--pre"], sd_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "allow")

    def test_modular_coder_green_contract_enforcement(self):
        conv_id = "test-coder-green-sess"
        # 1. Attempt GREEN without running tests -> denied
        green_msg = json.dumps({
            "test_status": "GREEN",
            "files_modified": ["src/app.py"],
            "files_created": [],
            "line_counts": {"src/app.py": 50}
        })
        finish_payload = {
            "conversationId": conv_id,
            "subagentRole": "modular-coder",
            "toolCall": {"name": "send_message", "args": {"Recipient": "parent-1", "Message": green_msg}},
        }
        code, out, _ = run_script("subagent_lifecycle_gate.py", ["--subagent-finish"], finish_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "deny")
        self.assertIn("cannot report test_status GREEN without executing a test command", out.get("reason", ""))

        # 2. Run a real test runner command
        test_cmd_payload = {
            "conversationId": conv_id,
            "CommandLine": "pytest tests/test_app.py"
        }
        code, out, _ = run_script("command_safety_gate.py", [], test_cmd_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 3. Now GREEN report succeeds
        code, out, _ = run_script("subagent_lifecycle_gate.py", ["--subagent-finish"], finish_payload, self.env)
        self.assertEqual(code, 0)
        self.assertEqual(out.get("decision"), "allow")


class TestHooksAndGatesLatencyBudget(IsolatedHarnessTestCase):

    def test_latency_budget_under_150ms(self):
        payload_gate = {
            "toolCall": {
                "name": "write_to_file",
                "args": {"TargetFile": "/tmp/bench.py", "CodeContent": "x = 1\n"}
            }
        }
        payload_cmd = {"CommandLine": "git status"}

        # 1. Warm-up run to prime OS cache and python compilation
        run_script("gate_runner.py", ["--pre"], payload_gate, self.env)
        run_script("command_safety_gate.py", [], payload_cmd, self.env)

        # 2. Benchmark gate_runner --pre
        t0 = time.perf_counter()
        code_gate, out_gate, _ = run_script("gate_runner.py", ["--pre"], payload_gate, self.env)
        gate_duration_ms = (time.perf_counter() - t0) * 1000.0

        self.assertEqual(code_gate, 0)
        self.assertEqual(out_gate.get("decision"), "allow")
        self.assertLess(
            gate_duration_ms, 150.0,
            f"gate_runner --pre took {gate_duration_ms:.2f}ms (budget: <150ms)"
        )

        # 3. Benchmark command_safety_gate
        t0 = time.perf_counter()
        code_cmd, out_cmd, _ = run_script("command_safety_gate.py", [], payload_cmd, self.env)
        cmd_duration_ms = (time.perf_counter() - t0) * 1000.0

        self.assertEqual(code_cmd, 0)
        self.assertEqual(out_cmd.get("decision"), "allow")
        self.assertLess(
            cmd_duration_ms, 150.0,
            f"command_safety_gate took {cmd_duration_ms:.2f}ms (budget: <150ms)"
        )


if __name__ == "__main__":
    unittest.main()
