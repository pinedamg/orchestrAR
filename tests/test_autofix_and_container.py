#!/usr/bin/env python3
"""Unit tests for agnostic_autofix.py and container_runner.py."""
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from scripts import agnostic_autofix
from scripts.container_runner import ContainerRunner


class TestAgnosticAutofix(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.root_path = Path(self.temp_dir.name)

    def tearDown(self):
        self.temp_dir.cleanup()

    def test_find_project_root_with_git(self):
        git_dir = self.root_path / ".git"
        git_dir.mkdir()
        sub_dir = self.root_path / "src" / "deep"
        sub_dir.mkdir(parents=True)
        file_path = sub_dir / "test.py"
        file_path.write_text("x = 1\n")

        found = agnostic_autofix.find_project_root(file_path)
        self.assertEqual(found.resolve(), self.root_path.resolve())

    def test_find_project_root_with_package_json(self):
        pkg_file = self.root_path / "package.json"
        pkg_file.write_text('{"name": "test"}')
        sub_dir = self.root_path / "frontend" / "components"
        sub_dir.mkdir(parents=True)
        file_path = sub_dir / "Button.tsx"
        file_path.write_text("export const Button = () => null;")

        found = agnostic_autofix.find_project_root(file_path)
        self.assertEqual(found.resolve(), self.root_path.resolve())

    def test_find_project_root_with_pyproject(self):
        pyproj = self.root_path / "pyproject.toml"
        pyproj.write_text("[tool.ruff]\n")
        file_path = self.root_path / "app.py"
        file_path.write_text("x = 1\n")

        found = agnostic_autofix.find_project_root(file_path)
        self.assertEqual(found.resolve(), self.root_path.resolve())

    @patch("subprocess.run")
    def test_detect_and_fix_python_ruff(self, mock_run):
        (self.root_path / "pyproject.toml").write_text("[tool.ruff]\n")
        file_path = self.root_path / "app.py"
        file_path.write_text("x = 1\n")

        mock_res = MagicMock()
        mock_res.returncode = 0
        mock_run.return_value = mock_res

        ok, msg = agnostic_autofix.detect_and_fix(file_path)
        self.assertTrue(ok)
        self.assertIn("Auto-fixed with: ruff format", msg)
        mock_run.assert_called_once()
        cmd = mock_run.call_args[0][0]
        self.assertEqual(cmd[:2], ["ruff", "format"])

    @patch("subprocess.run")
    def test_detect_and_fix_python_failure(self, mock_run):
        (self.root_path / "pyproject.toml").write_text("[tool.ruff]\n")
        file_path = self.root_path / "app.py"
        file_path.write_text("x = 1\n")

        mock_res = MagicMock()
        mock_res.returncode = 1
        mock_res.stderr = "SyntaxError: invalid syntax"
        mock_run.return_value = mock_res

        ok, msg = agnostic_autofix.detect_and_fix(file_path)
        self.assertFalse(ok)
        self.assertIn("Auto-fix failed", msg)
        self.assertIn("SyntaxError", msg)

    @patch("subprocess.run")
    def test_detect_and_fix_typescript_npm_script(self, mock_run):
        pkg_json = self.root_path / "package.json"
        pkg_json.write_text('{"scripts": {"format": "prettier --write ."}}')
        file_path = self.root_path / "src" / "index.ts"
        file_path.parent.mkdir(parents=True)
        file_path.write_text("const a = 1;")

        mock_res = MagicMock()
        mock_res.returncode = 0
        mock_run.return_value = mock_res

        ok, msg = agnostic_autofix.detect_and_fix(file_path)
        self.assertTrue(ok)
        self.assertIn("Auto-fixed with: npm run", msg)
        cmd = mock_run.call_args[0][0]
        self.assertEqual(cmd[:4], ["npm", "run", "format", "--"])

    @patch("subprocess.run")
    def test_detect_and_fix_rustfmt(self, mock_run):
        file_path = self.root_path / "main.rs"
        file_path.write_text("fn main() {}\n")

        mock_res = MagicMock()
        mock_res.returncode = 0
        mock_run.return_value = mock_res

        ok, msg = agnostic_autofix.detect_and_fix(file_path)
        self.assertTrue(ok)
        self.assertIn("Auto-fixed with: rustfmt", msg)
        cmd = mock_run.call_args[0][0]
        self.assertEqual(cmd[0], "rustfmt")

    @patch("subprocess.run")
    def test_detect_and_fix_gofmt(self, mock_run):
        file_path = self.root_path / "main.go"
        file_path.write_text("package main\n")

        mock_res = MagicMock()
        mock_res.returncode = 0
        mock_run.return_value = mock_res

        ok, msg = agnostic_autofix.detect_and_fix(file_path)
        self.assertTrue(ok)
        self.assertIn("Auto-fixed with: gofmt -w", msg)

    def test_detect_and_fix_unknown_filetype(self):
        file_path = self.root_path / "notes.txt"
        file_path.write_text("plain text")

        ok, msg = agnostic_autofix.detect_and_fix(file_path)
        self.assertTrue(ok)
        self.assertIn("No formatter detected", msg)


class TestContainerRunner(unittest.TestCase):
    def setUp(self):
        self.runner = ContainerRunner()
        self.runner.docker_bin = "/usr/bin/docker"
        self.temp_dir = tempfile.TemporaryDirectory()
        self.workdir = Path(self.temp_dir.name)

    def tearDown(self):
        self.temp_dir.cleanup()

    @patch.object(ContainerRunner, "is_docker_available", return_value=False)
    def test_run_sandboxed_command_docker_unavailable(self, mock_docker_avail):
        code, stdout, stderr = self.runner.run_sandboxed_command(["echo", "hi"], self.workdir)
        self.assertEqual(code, 1)
        self.assertEqual(stdout, "")
        self.assertEqual(stderr, "Docker daemon unavailable")

    @patch.object(ContainerRunner, "is_docker_available", return_value=True)
    @patch("subprocess.run")
    def test_run_sandboxed_command_flags(self, mock_run, mock_docker_avail):
        mock_res = MagicMock()
        mock_res.returncode = 0
        mock_res.stdout = "hello sandbox"
        mock_res.stderr = ""
        mock_run.return_value = mock_res

        cmd = ["pytest", "tests/"]
        env_vars = {"TEST_ENV": "1", "CI": "true"}
        code, out, err = self.runner.run_sandboxed_command(
            command=cmd,
            workdir=self.workdir,
            env_vars=env_vars,
            timeout_seconds=60,
        )

        self.assertEqual(code, 0)
        self.assertEqual(out, "hello sandbox")
        mock_run.assert_called_once()

        executed_cmd = mock_run.call_args[0][0]
        # Verify network isolation flag
        self.assertIn("--network", executed_cmd)
        idx_net = executed_cmd.index("--network")
        self.assertEqual(executed_cmd[idx_net + 1], "none")

        # Verify read-only workspace mount flag :ro
        expected_mount = f"{self.workdir.resolve()}:/workspace:ro"
        self.assertIn("-v", executed_cmd)
        self.assertIn(expected_mount, executed_cmd)

        # Verify env vars
        self.assertIn("-e", executed_cmd)
        self.assertIn("TEST_ENV=1", executed_cmd)
        self.assertIn("CI=true", executed_cmd)

        # Verify timeout passed
        self.assertEqual(mock_run.call_args[1].get("timeout"), 60)

    @patch.object(ContainerRunner, "is_docker_available", return_value=True)
    @patch("subprocess.run")
    def test_run_sandboxed_command_timeout(self, mock_run, mock_docker_avail):
        mock_run.side_effect = subprocess.TimeoutExpired(cmd="docker run", timeout=15)

        code, out, err = self.runner.run_sandboxed_command(
            command=["sleep", "30"],
            workdir=self.workdir,
            timeout_seconds=15,
        )

        self.assertEqual(code, 124)
        self.assertEqual(out, "")
        self.assertIn("Sandbox execution timed out after 15s", err)

    @patch.object(ContainerRunner, "is_docker_available", return_value=True)
    @patch("subprocess.run")
    def test_run_sandboxed_command_generic_exception(self, mock_run, mock_docker_avail):
        mock_run.side_effect = OSError("Docker socket broken")

        code, out, err = self.runner.run_sandboxed_command(
            command=["echo", "1"],
            workdir=self.workdir,
        )

        self.assertEqual(code, 1)
        self.assertEqual(out, "")
        self.assertIn("Sandbox invocation error: Docker socket broken", err)


if __name__ == "__main__":
    unittest.main()
