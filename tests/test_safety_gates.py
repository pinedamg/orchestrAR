#!/usr/bin/env python3
"""Tests for command_safety_gate.py and gate_runner.py."""
import json
import subprocess
import sys
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for d in (REPO_ROOT, SCRIPTS_DIR):
    if str(d) not in sys.path:
        sys.path.insert(0, str(d))

COMMAND_SAFETY_GATE = SCRIPTS_DIR / "command_safety_gate.py"
GATE_RUNNER = SCRIPTS_DIR / "gate_runner.py"


import os
import tempfile


class HermeticDbTestCase(unittest.TestCase):
    def setUp(self):
        self.tmp_db = tempfile.NamedTemporaryFile(suffix=".db", delete=False)
        self.tmp_db.close()
        self.tmp_telem = tempfile.NamedTemporaryFile(suffix=".db", delete=False)
        self.tmp_telem.close()
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": self.tmp_db.name,
            "HARNESS_TELEMETRY_DB": self.tmp_telem.name,
        }

    def tearDown(self):
        for f in (self.tmp_db.name, self.tmp_telem.name):
            p = Path(f)
            if p.exists():
                p.unlink(missing_ok=True)
            for ext in ("-wal", "-shm"):
                wal = Path(f"{f}{ext}")
                if wal.exists():
                    wal.unlink(missing_ok=True)


class TestCommandSafetyGate(HermeticDbTestCase):

    def run_gate(self, stdin_data: str) -> dict:
        proc = subprocess.run(
            [sys.executable, str(COMMAND_SAFETY_GATE)],
            input=stdin_data,
            capture_output=True,
            text=True,
            env=getattr(self, "env", None),
            check=False,
        )
        self.assertEqual(proc.returncode, 0)
        return json.loads(proc.stdout.strip())

    def test_empty_or_invalid_stdin(self):
        self.assertEqual(self.run_gate("")["decision"], "deny")
        self.assertEqual(self.run_gate("not-json")["decision"], "deny")
        self.assertEqual(self.run_gate("{}")["decision"], "allow")

    def test_safe_commands(self):
        for cmd in ("ls -la", "git status", "git pull origin main", "python3 -m unittest", "rm test_temp.txt"):
            res = self.run_gate(json.dumps({"CommandLine": cmd}))
            self.assertEqual(res["decision"], "allow", f"Failed for {cmd}")

    def test_destructive_rm(self):
        bad_cmds = [
            "rm -rf /", "rm -rf /var/log", "rm -rf *", "rm -rf .*", "rm -fr ~",
            "rm -r -f $HOME", "rm -rf relative/path", "rm -rf ./build", "rm -fr foo/bar",
            "rm --recursive --force /", "rm -r --force ./dist", "rm -f --recursive ./tmp",
            "rm -rfv /var/tmp", "rm -R -f /tmp/cache",
        ]
        for cmd in bad_cmds:
            for arg_key in ("CommandLine", "commandLine", "command", "cmd"):
                payload = json.dumps({"toolCall": {"name": "run_command", "args": {arg_key: cmd}}})
                res = self.run_gate(payload)
                self.assertEqual(res["decision"], "deny", f"Should block: {cmd} with key {arg_key}")
                self.assertIn("COMMAND SAFETY GATE", res["reason"])

    def test_destructive_git(self):
        bad_cmds = [
            "git push origin main --force",
            "git push -f",
            "git push origin -f",
            "git push --force origin main",
            "git reset --hard",
            "git reset --hard HEAD",
            "git reset --hard HEAD~",
            "git reset --hard HEAD~2",
            "git reset --hard origin/main",
            "git clean -fd",
            "git clean -f",
            "git clean -fx",
            "git clean -xdf",
        ]
        for cmd in bad_cmds:
            payload = json.dumps({"args": {"command": cmd}})
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "deny", f"Should block: {cmd}")

    def test_safe_force_with_lease(self):
        import hashlib
        from harness_state import HarnessStateManager
        mgr = HarnessStateManager(self.tmp_db.name)

        safe_cmds = [
            "git push origin main --force-with-lease",
            "git push --force-with-lease origin main",
            "git push origin feature --force-with-lease",
        ]
        for cmd in safe_cmds:
            cmd_hash = hashlib.sha256(cmd.encode("utf-8")).hexdigest()[:16]
            mgr.grant_hitl_approval(cmd_hash)
            payload = json.dumps({"args": {"command": cmd}})
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "allow", f"Should allow: {cmd}")

    def test_destructive_sql(self):
        bad_cmds = [
            "psql -c 'DROP DATABASE production'",
            "mysql -e 'TRUNCATE TABLE users'",
            "psql -c 'DROP SCHEMA public CASCADE'",
        ]
        for cmd in bad_cmds:
            payload = json.dumps({"CommandLine": cmd})
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "deny", f"Should block: {cmd}")

    def test_interactive_watchers_blocked(self):
        blocked = [
            "gh pr checks 123 --watch",
            "gh pr checks --watch",
            "npm test -- --watch",
            "vitest --watch",
            "jest -w",
            "next dev",
            "npm run dev",
            "rails s",
        ]
        for cmd in blocked:
            payload = json.dumps({"CommandLine": cmd})
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "deny", f"Should block interactive: {cmd}")

    def test_chained_hitl_blocked_without_approval(self):
        chained = [
            "cd client && gh pr merge 85",
            "rtk git push origin main",
            "git push -u origin main",
            "git push --set-upstream origin main",
            "git push origin HEAD:main",
            "git push origin master",
            "wrangler deploy",
            "bundle exec rails db:migrate",
            "rails db:rollback",
            "npx prisma migrate deploy",
        ]
        for cmd in chained:
            payload = json.dumps({"CommandLine": cmd})
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "deny", f"Should require HITL: {cmd}")

    def test_hitl_quoted_strings_not_false_positive(self):
        safe_quoted = [
            'herdr agent prompt --message "Please run git push origin main or coolify deploy"',
            "echo 'wrangler deploy and gh pr merge 10'",
            'git commit -m "fix rails db:migrate and prisma migrate issues"',
        ]
        for cmd in safe_quoted:
            payload = json.dumps({"CommandLine": cmd})
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "allow", f"Quoted text should not trigger HITL: {cmd}")

    def test_hitl_approval_via_ask_question_unblocks_retry(self):
        subagent_gate = SCRIPTS_DIR / "subagent_lifecycle_gate.py"
        cmd = "git push origin main"
        session_id = "conv-hitl-test"
        payload_cmd = json.dumps({"conversationId": session_id, "CommandLine": cmd})

        # 1. First attempt is denied by HITL REQUIRED
        res1 = self.run_gate(payload_cmd)
        self.assertEqual(res1["decision"], "deny")
        self.assertIn("HITL REQUIRED", res1["reason"])

        # 2. Agent calls ask_question -> triggers subagent_lifecycle_gate.py --hitl-pause
        payload_ask = json.dumps({"conversationId": session_id, "toolCall": {"name": "ask_question"}})
        proc = subprocess.run(
            [sys.executable, str(subagent_gate), "--hitl-pause"],
            input=payload_ask,
            capture_output=True,
            text=True,
            env=self.env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0)
        self.assertEqual(json.loads(proc.stdout.strip())["decision"], "allow")

        # 3. Retry of the exact command now succeeds
        res2 = self.run_gate(payload_cmd)
        self.assertEqual(res2["decision"], "allow")

    def test_external_agent_managed_bypass(self):
        env_pc = {**self.env, "EXTERNAL_AGENT_MANAGED": "1"}
        proc = subprocess.run(
            [sys.executable, str(COMMAND_SAFETY_GATE)],
            input=json.dumps({"CommandLine": "rm -rf /"}),
            capture_output=True,
            text=True,
            env=env_pc,
            check=False,
        )
        self.assertEqual(proc.returncode, 0)
        self.assertEqual(proc.stdout.strip(), "")

    def test_circuit_breaker_repeated_commands(self):
        import uuid
        cmd = "echo 'testing circuit breaker unique'"
        session_id = f"cb-session-{uuid.uuid4().hex[:8]}"
        payload = json.dumps({"conversationId": session_id, "CommandLine": cmd})
        # Execute 4 times -> allowed
        for _ in range(4):
            res = self.run_gate(payload)
            self.assertEqual(res["decision"], "allow")
        # 5th time (recent >= 4) -> circuit breaker tripped
        res = self.run_gate(payload)
        self.assertEqual(res["decision"], "deny")
        self.assertIn("CIRCUIT BREAKER", res["reason"])


class TestGateRunner(HermeticDbTestCase):
    def run_runner(self, args: list[str], stdin_data: str) -> tuple[int, dict, str]:
        proc = subprocess.run(
            [sys.executable, str(GATE_RUNNER)] + args,
            input=stdin_data,
            capture_output=True,
            text=True,
            env=getattr(self, "env", None),
            check=False,
        )
        data = json.loads(proc.stdout.strip()) if proc.stdout.strip() else {}
        return proc.returncode, data, proc.stderr

    def test_no_args(self):
        code, data, _ = self.run_runner([], "")
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "allow")

    def test_pre_safe_file(self):
        payload = json.dumps({
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": "/tmp/test_safe.py",
                    "CodeContent": "print('hello world')\n"
                }
            }
        })
        code, data, _ = self.run_runner(["--pre"], payload)
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "allow")

    def test_pre_god_file(self):
        huge_code = "\n".join([f"x_{i} = {i}" for i in range(450)])
        payload = json.dumps({
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": "/tmp/test_huge.py",
                    "CodeContent": huge_code
                }
            }
        })
        code, data, _ = self.run_runner(["--pre"], payload)
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "deny")
        self.assertIn("ANTI-GOD-FILE GATE", data.get("reason", ""))

    def test_pre_ui_file_without_mockup(self):
        payload = json.dumps({
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": "/tmp/test_ui.tsx",
                    "CodeContent": "export const Button = () => <button>Click</button>;"
                }
            }
        })
        code, data, _ = self.run_runner(["--pre"], payload)
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "deny")
        self.assertIn("UI Gate", data.get("reason", ""))

    def test_pre_empty_catch(self):
        code_str = "try:\n    do_something()\nexcept Exception:\n    pass\n"
        payload = json.dumps({
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": "/tmp/test_catch.py",
                    "CodeContent": code_str
                }
            }
        })
        code, data, _ = self.run_runner(["--pre"], payload)
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "deny")
        self.assertIn("CODE QUALITY GATE", data.get("reason", ""))

    def test_post_runs_and_exits_zero(self):
        payload = json.dumps({
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": "/tmp/test_safe.py"
                }
            }
        })
        code, data, _ = self.run_runner(["--post"], payload)
        self.assertEqual(code, 0)
        self.assertEqual(data, {})

    def test_pre_god_file_auto_heal_resolution(self):
        huge_code = "\n".join([f"x_{i} = {i}" for i in range(450)])
        payload = json.dumps({
            "toolCall": {
                "name": "write_to_file",
                "args": {
                    "TargetFile": "/tmp/test_huge_heal.py",
                    "CodeContent": huge_code
                }
            }
        })
        code, data, _ = self.run_runner(["--pre"], payload)
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "deny")
        self.assertIn("ANTI-GOD-FILE GATE", data.get("reason", ""))
        self.assertIn("[ID: ERR-004]", data.get("reason", ""))

    def test_normalized_args_support(self):
        huge_code = "\n".join([f"x_{i} = {i}" for i in range(450)])
        payload = json.dumps({
            "tool_call": {
                "name": "write_to_file",
                "args": {
                    "target_file": "/tmp/test_huge_norm.py",
                    "content": huge_code
                }
            }
        })
        code, data, _ = self.run_runner(["--pre"], payload)
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "deny")
        self.assertIn("ANTI-GOD-FILE GATE", data.get("reason", ""))

        payload_safe = json.dumps({
            "tool_call": {
                "name": "write_to_file",
                "args": {
                    "file_path": "/tmp/test_safe_norm.py",
                    "content": "x = 1\n"
                }
            }
        })
        code, data, _ = self.run_runner(["--pre"], payload_safe)
        self.assertEqual(code, 0)
        self.assertEqual(data.get("decision"), "allow")

    def test_ui_gate_d02_existing_file_allowed(self):
        import tempfile
        with tempfile.NamedTemporaryFile(suffix=".tsx", mode="w", delete=False) as f:
            f.write("export const Comp = () => <div>Hello</div>;\n")
            temp_path = f.name
        try:
            payload = json.dumps({
                "toolCall": {
                    "name": "write_to_file",
                    "args": {
                        "TargetFile": temp_path,
                        "CodeContent": "export const Comp = () => <div>Updated</div>;\n"
                    }
                }
            })
            code, data, _ = self.run_runner(["--pre"], payload)
            self.assertEqual(code, 0)
            self.assertEqual(data.get("decision"), "allow")
        finally:
            if Path(temp_path).exists():
                Path(temp_path).unlink()


if __name__ == "__main__":
    unittest.main()
