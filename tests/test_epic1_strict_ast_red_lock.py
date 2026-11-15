#!/usr/bin/env python3
"""EPIC-1 Slice 1.3 RED tests: Incremental strict AST gates and PreToolUse TDD RED-Lock."""

import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))


def _make_long_function(name: str = "long_worker", body_lines: int = 28) -> str:
    body = "\n".join(f"    x += {i}" for i in range(body_lines))
    return f"def {name}(x: int) -> int:\n{body}\n    return x\n"


class TestIncrementalStrictAstGates(unittest.TestCase):
    """Tests for incremental strict AST rules in code_quality_gate, check_god_files, and gate_runner."""

    def setUp(self) -> None:
        self._tmpdir = tempfile.TemporaryDirectory()
        self.tmp_path = Path(self._tmpdir.name)
        self.db_path = self.tmp_path / "harness.db"

    def tearDown(self) -> None:
        self._tmpdir.cleanup()

    def _run_gate_pre(self, payload: dict, env_overrides: dict[str, str] | None = None) -> dict:
        env = os.environ.copy()
        env["HARNESS_STATE_DB"] = str(self.db_path)
        env.pop("STRICT_AST_GATES", None)
        env.pop("SKIP_TDD_RED_LOCK", None)
        if env_overrides:
            env.update(env_overrides)
        proc = subprocess.run(
            [sys.executable, str(SCRIPTS_DIR / "gate_runner.py"), "--pre"],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=env,
            timeout=10,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr)
        return json.loads(proc.stdout.strip().splitlines()[-1])

    def test_legacy_existing_file_without_strict_only_warns_on_long_function(self) -> None:
        import check_god_files
        import code_quality_gate

        existing_file = self.tmp_path / "legacy_module.py"
        existing_code = "def short_fn() -> int:\n    return 1\n"
        existing_file.write_text(existing_code, encoding="utf-8")
        long_code = _make_long_function("legacy_long_fn", body_lines=28)

        with patch.dict(os.environ, {"STRICT_AST_GATES": "0"}, clear=False):
            violations, warnings = code_quality_gate.analyze_code(str(existing_file), existing_code, long_code)
            self.assertEqual(violations, [])
            self.assertTrue(any("25 lines" in w for w in warnings), warnings)

            cgf_res = check_god_files.evaluate_content(long_code, str(existing_file), existing_lines=len(existing_code.splitlines()))
            self.assertNotEqual(cgf_res["status"], "REJECT")

        payload = {
            "toolCall": {
                "name": "edit_file",
                "args": {
                    "Path": str(existing_file),
                    "Target": existing_code,
                    "Replacement": long_code,
                },
            }
        }
        gate_res = self._run_gate_pre(payload, {"STRICT_AST_GATES": "0", "SKIP_TDD_RED_LOCK": "1"})
        self.assertEqual(gate_res.get("decision"), "allow")

    def test_new_file_hard_blocks_long_function(self) -> None:
        import check_god_files
        import code_quality_gate

        new_file = self.tmp_path / "brand_new_module.py"
        long_code = _make_long_function("new_long_fn", body_lines=28)

        with patch.dict(os.environ, {"STRICT_AST_GATES": "0"}, clear=False):
            violations, _ = code_quality_gate.analyze_code(str(new_file), "", long_code)
            self.assertTrue(violations, "Expected new file >25L function to be a violation")

            cgf_res = check_god_files.evaluate_content(long_code, str(new_file), existing_lines=0)
            self.assertEqual(cgf_res["status"], "REJECT")

        payload = {
            "toolCall": {
                "name": "write_file",
                "args": {"Path": str(new_file), "Content": long_code},
            }
        }
        gate_res = self._run_gate_pre(payload, {"SKIP_TDD_RED_LOCK": "1"})
        self.assertEqual(gate_res.get("decision"), "deny")

    def test_strict_ast_env_hard_blocks_long_function_on_existing_file(self) -> None:
        import check_god_files
        import code_quality_gate

        existing_file = self.tmp_path / "existing_strict.py"
        existing_code = "def short_fn() -> int:\n    return 1\n"
        existing_file.write_text(existing_code, encoding="utf-8")
        long_code = _make_long_function("strict_long_fn", body_lines=28)

        with patch.dict(os.environ, {"STRICT_AST_GATES": "1"}, clear=False):
            violations, _ = code_quality_gate.analyze_code(str(existing_file), existing_code, long_code)
            self.assertTrue(violations, "Expected STRICT_AST_GATES=1 to reject >25L function")

            cgf_res = check_god_files.evaluate_content(long_code, str(existing_file), existing_lines=len(existing_code.splitlines()))
            self.assertEqual(cgf_res["status"], "REJECT")

        payload = {
            "toolCall": {
                "name": "edit_file",
                "args": {
                    "Path": str(existing_file),
                    "Target": existing_code,
                    "Replacement": long_code,
                },
            }
        }
        gate_res = self._run_gate_pre(payload, {"STRICT_AST_GATES": "1", "SKIP_TDD_RED_LOCK": "1"})
        self.assertEqual(gate_res.get("decision"), "deny")

    def test_strict_mode_hard_blocks_bare_except_even_with_print(self) -> None:
        import check_god_files
        import code_quality_gate

        new_file = self.tmp_path / "bare_except_probe.py"
        bare_except_code = "def risky_op() -> int:\n    try:\n        return 1\n    except:\n        print('x')\n        return 0\n"

        with patch.dict(os.environ, {"STRICT_AST_GATES": "1"}, clear=False):
            violations, _ = code_quality_gate.analyze_code(str(new_file), "", bare_except_code)
            self.assertTrue(violations, "Bare except: with print must be hard-blocked")

            cgf_res = check_god_files.evaluate_content(bare_except_code, str(new_file), existing_lines=0)
            self.assertEqual(cgf_res["status"], "REJECT")

        payload = {
            "toolCall": {
                "name": "write_file",
                "args": {"Path": str(new_file), "Content": bare_except_code},
            }
        }
        gate_res = self._run_gate_pre(payload, {"STRICT_AST_GATES": "1", "SKIP_TDD_RED_LOCK": "1"})
        self.assertEqual(gate_res.get("decision"), "deny")

    def test_strict_mode_hard_blocks_silent_except_exception_pass(self) -> None:
        import check_god_files
        import code_quality_gate

        new_file = self.tmp_path / "silent_except_probe.py"
        silent_code = "def silent_op() -> None:\n    try:\n        _ = 1 / 1\n    except Exception:\n        pass\n"

        with patch.dict(os.environ, {"STRICT_AST_GATES": "1"}, clear=False):
            violations, _ = code_quality_gate.analyze_code(str(new_file), "", silent_code)
            self.assertTrue(violations, "Silent except Exception: pass must be hard-blocked")

            cgf_res = check_god_files.evaluate_content(silent_code, str(new_file), existing_lines=0)
            self.assertEqual(cgf_res["status"], "REJECT")

        payload = {
            "toolCall": {
                "name": "write_file",
                "args": {"Path": str(new_file), "Content": silent_code},
            }
        }
        gate_res = self._run_gate_pre(payload, {"STRICT_AST_GATES": "1", "SKIP_TDD_RED_LOCK": "1"})
        self.assertEqual(gate_res.get("decision"), "deny")


class TestPreToolUseTddRedLock(unittest.TestCase):
    """Tests for PreToolUse TDD RED-Lock enforcement in gate_runner.py --pre."""

    def setUp(self) -> None:
        self._tmpdir = tempfile.TemporaryDirectory()
        self.db_path = Path(self._tmpdir.name) / "harness.db"

    def tearDown(self) -> None:
        self._tmpdir.cleanup()

    def _run_gate_pre(self, payload: dict, env_overrides: dict[str, str] | None = None) -> dict:
        env = os.environ.copy()
        env["HARNESS_STATE_DB"] = str(self.db_path)
        env.pop("SKIP_TDD_RED_LOCK", None)
        if env_overrides:
            env.update(env_overrides)
        proc = subprocess.run(
            [sys.executable, str(SCRIPTS_DIR / "gate_runner.py"), "--pre"],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=env,
            timeout=10,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr)
        return json.loads(proc.stdout.strip().splitlines()[-1])

    def test_new_production_file_denied_without_recent_test_invocation(self) -> None:
        valid_code = "def probe() -> int:\n    return 42\n"
        for target in ("scripts/_tmp_redlock_probe.py", "src/tmp_probe.py"):
            payload = {
                "conversationId": "conv-redlock-deny",
                "toolCall": {
                    "name": "write_file",
                    "args": {"Path": str(REPO_ROOT / target), "Content": valid_code},
                },
            }
            res = self._run_gate_pre(payload)
            self.assertEqual(res.get("decision"), "deny", f"Expected deny for {target}: {res}")
            reason = res.get("reason", "").lower()
            self.assertTrue(
                "red-lock" in reason or "red lock" in reason or "tdd" in reason,
                f"Expected RED-Lock/TDD reason, got: {res}",
            )

    def test_tests_and_docs_are_exempt_from_red_lock(self) -> None:
        for target, content in (
            ("tests/test_tmp_probe.py", "import unittest\nclass T(unittest.TestCase):\n    pass\n"),
            ("docs/tmp_probe.md", "# Probe Spec\n"),
        ):
            payload = {
                "conversationId": "conv-redlock-exempt",
                "toolCall": {
                    "name": "write_file",
                    "args": {"Path": str(REPO_ROOT / target), "Content": content},
                },
            }
            res = self._run_gate_pre(payload)
            self.assertEqual(res.get("decision"), "allow", f"Expected allow for {target}: {res}")

    def test_recent_test_invocation_unlocks_production_write(self) -> None:
        from scripts.harness_state import HarnessStateManager

        conv_id = "conv-redlock-unlocked"
        mgr = HarnessStateManager(self.db_path)
        mgr.record_tool_invocation(conv_id, "run_command", "pytest", "test", "allow")

        payload = {
            "conversationId": conv_id,
            "toolCall": {
                "name": "write_file",
                "args": {
                    "Path": str(REPO_ROOT / "scripts/_tmp_redlock_probe.py"),
                    "Content": "def probe() -> int:\n    return 1\n",
                },
            },
        }
        res = self._run_gate_pre(payload)
        self.assertEqual(res.get("decision"), "allow", res)

    def test_skip_tdd_red_lock_env_unlocks_production_write(self) -> None:
        payload = {
            "conversationId": "conv-redlock-skip",
            "toolCall": {
                "name": "write_file",
                "args": {
                    "Path": str(REPO_ROOT / "scripts/_tmp_redlock_probe.py"),
                    "Content": "def probe() -> int:\n    return 1\n",
                },
            },
        }
        res = self._run_gate_pre(payload, {"SKIP_TDD_RED_LOCK": "1"})
        self.assertEqual(res.get("decision"), "allow", res)


if __name__ == "__main__":
    unittest.main()
