#!/usr/bin/env python3
"""EPIC-1 Slice 1.1 RED tests: pyproject.toml, fast_path_gateway, and orchestrar_cli."""

import io
import re
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))


def _load_pyproject_toml(path: Path) -> dict:
    raw_bytes = path.read_bytes()
    try:
        import tomllib  # Python 3.11+

        return tomllib.loads(raw_bytes.decode("utf-8"))
    except ModuleNotFoundError:
        text = raw_bytes.decode("utf-8")

        def section(name: str) -> str:
            m = re.search(rf"^\[{re.escape(name)}\]\s*\n(.*?)(?=^\[|\Z)", text, flags=re.M | re.S)
            return m.group(1) if m else ""

        proj = section("project")
        opt = section("project.optional-dependencies")
        scripts = section("project.scripts")
        deps_match = re.search(r"dependencies\s*=\s*\[(.*?)\]", proj, flags=re.S)
        evals_match = re.search(r"evals\s*=\s*\[(.*?)\]", opt, flags=re.S)
        script_match = re.search(r'orchestrar\s*=\s*"([^"]+)"', scripts)
        return {
            "project": {
                "dependencies": [] if (deps_match and not deps_match.group(1).strip()) else ["non-empty"],
                "optional-dependencies": {
                    "evals": re.findall(r'"([^"]+)"', evals_match.group(1)) if evals_match else [],
                },
                "scripts": {"orchestrar": script_match.group(1)} if script_match else {},
            }
        }


class TestPyprojectConfiguration(unittest.TestCase):
    """Contract tests for zero-dep kernel, [evals] extras, and console script."""

    def test_pyproject_zero_deps_evals_and_entrypoint(self) -> None:
        data = _load_pyproject_toml(REPO_ROOT / "pyproject.toml")
        project = data["project"]
        self.assertEqual(project.get("dependencies"), [])

        evals = project.get("optional-dependencies", {}).get("evals", [])
        for pkg in ("pydantic>=2.0", "inspect-ai", "deepeval", "ragas>=0.4"):
            self.assertIn(pkg, evals)

        scripts = project.get("scripts", {})
        self.assertEqual(scripts.get("orchestrar"), "scripts.orchestrar_cli:main")


class TestFastPathGateway(unittest.TestCase):
    """Hermetic unit tests for scripts.fast_path_gateway.match_fast_path."""

    def setUp(self) -> None:
        self._tmpdir = tempfile.TemporaryDirectory()
        self.db_path = Path(self._tmpdir.name) / "harness.db"

    def tearDown(self) -> None:
        self._tmpdir.cleanup()

    def test_agents_and_list_agents_shortcuts(self) -> None:
        from scripts.fast_path_gateway import match_fast_path

        for prompt in ("list agents", "agents"):
            res = match_fast_path(prompt, db_path=self.db_path)
            self.assertTrue(res["matched"])
            self.assertEqual(res["tokens_used"], 0)
            self.assertEqual(res["exit_code"], 0)
            for role in ("orchestrar", "code-engineer", "product-lead"):
                self.assertIn(role, res["output"])

    def test_help_and_question_mark_shortcuts(self) -> None:
        from scripts.fast_path_gateway import match_fast_path

        for prompt in ("help", "?"):
            res = match_fast_path(prompt, db_path=self.db_path)
            self.assertTrue(res["matched"])
            self.assertEqual(res["tokens_used"], 0)
            self.assertEqual(res["exit_code"], 0)
            self.assertTrue(res["output"].strip())

    def test_bang_safe_command_executes_without_shell(self) -> None:
        from scripts.fast_path_gateway import match_fast_path

        real_run = subprocess.run
        shell_flags = []

        def spy_run(*args, **kwargs):
            shell_flags.append(kwargs.get("shell", False))
            return real_run(*args, **kwargs)

        with patch("subprocess.run", side_effect=spy_run):
            res = match_fast_path("!echo hello", db_path=self.db_path)

        self.assertTrue(res["matched"])
        self.assertEqual(res["tokens_used"], 0)
        self.assertEqual(res["exit_code"], 0)
        self.assertIn("hello", res["output"])
        self.assertTrue(shell_flags and all(flag is False for flag in shell_flags))

    def test_bang_destructive_command_blocked_with_zero_execution(self) -> None:
        from scripts.fast_path_gateway import match_fast_path

        with patch("subprocess.run") as mock_run:
            res = match_fast_path("!rm -rf /", db_path=self.db_path)

        self.assertTrue(res["matched"])
        self.assertEqual(res["tokens_used"], 0)
        self.assertNotEqual(res["exit_code"], 0)
        mock_run.assert_not_called()

    def test_task_list_and_tasks_with_taskfile_fallback(self) -> None:
        from scripts.fast_path_gateway import match_fast_path

        with patch("shutil.which", return_value=None):
            for prompt in ("task --list", "tasks"):
                res = match_fast_path(prompt, db_path=self.db_path)
                self.assertTrue(res["matched"])
                self.assertEqual(res["tokens_used"], 0)
                self.assertEqual(res["exit_code"], 0)
                self.assertIn("verify", res["output"])
                self.assertIn("test", res["output"])

    def test_status_and_slash_status_include_locks_and_gate_metrics(self) -> None:
        from scripts.fast_path_gateway import match_fast_path
        from scripts.harness_state import HarnessStateManager

        mgr = HarnessStateManager(self.db_path)
        mgr.set_subagent_lock("conv-status-1", "code-engineer", parent_id="root-1")
        mgr.record_tool_invocation("sess-status-1", "Bash", "hash123", "low", "allow")

        for prompt in ("status", "/status"):
            res = match_fast_path(prompt, db_path=self.db_path)
            self.assertTrue(res["matched"])
            self.assertEqual(res["tokens_used"], 0)
            self.assertEqual(res["exit_code"], 0)
            self.assertIn("code-engineer", res["output"])
            self.assertRegex(res["output"].lower(), r"gate|allow|lock")

    def test_unmatched_agentic_prompt_returns_unmatched_zero_tokens(self) -> None:
        from scripts.fast_path_gateway import match_fast_path

        res = match_fast_path("implement feature x in scripts/foo.py", db_path=self.db_path)
        self.assertFalse(res["matched"])
        self.assertEqual(res["tokens_used"], 0)


class TestOrchestrarCli(unittest.TestCase):
    """Hermetic CLI invocation tests for scripts.orchestrar_cli.main."""

    def setUp(self) -> None:
        self._tmpdir = tempfile.TemporaryDirectory()
        self.db_path = Path(self._tmpdir.name) / "harness.db"

    def tearDown(self) -> None:
        self._tmpdir.cleanup()

    def _invoke(self, argv: list[str]) -> tuple[int, str, str]:
        from scripts.orchestrar_cli import main

        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = main(argv)
        return code, out.getvalue(), err.getvalue()

    def test_cli_status_ticker_replay_and_fast_path_agents(self) -> None:
        from scripts.harness_state import HarnessStateManager

        mgr = HarnessStateManager(self.db_path)
        mgr.record_agent_span("span-1", "sess-replay-1", "orchestrar", "code-engineer", status="completed")

        code_status, out_status, _ = self._invoke(["--status", "--db-path", str(self.db_path)])
        self.assertEqual(code_status, 0)
        self.assertTrue(out_status.strip())

        code_ticker, _, _ = self._invoke(["--ticker", "--once", "--db-path", str(self.db_path)])
        self.assertEqual(code_ticker, 0)

        code_replay, _, _ = self._invoke(["--replay", "--session-id", "sess-replay-1", "--db-path", str(self.db_path)])
        self.assertEqual(code_replay, 0)

        code_agents, out_agents, _ = self._invoke(["agents"])
        self.assertEqual(code_agents, 0)
        self.assertIn("orchestrar", out_agents)

    def test_cli_autonomous_bypasses_and_interactive_blocks_ambiguous_prompt(self) -> None:
        code_auto, _, _ = self._invoke(["--autonomous", "--db-path", str(self.db_path), "improve auth"])
        self.assertEqual(code_auto, 0)

        code_inter, _, _ = self._invoke(["--interactive", "--db-path", str(self.db_path), "improve auth"])
        self.assertNotEqual(code_inter, 0)


if __name__ == "__main__":
    unittest.main()
