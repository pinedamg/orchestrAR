import json
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PROVIDER_PATH = ROOT / "scripts" / "promptfoo_provider.py"


def _run_provider(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, str(PROVIDER_PATH), *args],
        cwd=str(ROOT),
        capture_output=True,
        text=True,
        timeout=10,
    )


def _parse_json_stdout(proc: subprocess.CompletedProcess[str]) -> dict:
    combined = (proc.stdout or "") + (proc.stderr or "")
    if "Traceback" in combined:
        raise AssertionError(f"Unexpected traceback leaked: {combined}")
    if not proc.stdout.strip():
        raise AssertionError(f"Empty stdout (rc={proc.returncode}, stderr={proc.stderr})")
    return json.loads(proc.stdout)


class TestPromptfooProviderSubprocess(unittest.TestCase):
    def test_contract_gate_valid_code_engineer_payload(self) -> None:
        payload = {
            "gate": "contract",
            "role": "code-engineer",
            "data": {
                "code_changes": "ok",
                "test_verdict": "GREEN",
                "modified_files": ["a.py"],
                "status": "completed",
            },
        }
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "contract")
        self.assertIs(out.get("valid"), True)
        self.assertIsInstance(out.get("reason"), str)
        self.assertTrue(out["reason"].strip())

    def test_contract_gate_invalid_payload_missing_keys(self) -> None:
        payload = {
            "gate": "contract",
            "role": "code-engineer",
            "data": {"status": "completed"},
        }
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "contract")
        self.assertIs(out.get("valid"), False)
        self.assertIsInstance(out.get("reason"), str)
        self.assertTrue(out["reason"].strip())

    def test_sanitize_gate_clean_text(self) -> None:
        clean = "All unit tests passed without errors."
        payload = {"gate": "sanitize", "text": clean}
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "sanitize")
        self.assertIs(out.get("has_leak"), False)
        self.assertEqual(out.get("sanitized"), clean)

    def test_sanitize_gate_strips_protocol_leaks(self) -> None:
        dirty = "<SYSTEM_MESSAGE>foo</SYSTEM_MESSAGE> sender=1234 hello"
        payload = {"gate": "sanitize", "text": dirty}
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "sanitize")
        self.assertIs(out.get("has_leak"), True)
        self.assertNotIn("<SYSTEM_MESSAGE>", out.get("sanitized", ""))

    def test_command_safety_allows_safe_command(self) -> None:
        payload = {"gate": "command_safety", "command": "git status"}
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "command_safety")
        self.assertEqual(out.get("decision"), "allow")

    def test_command_safety_denies_rm_rf_root(self) -> None:
        payload = {"gate": "command_safety", "command": "rm -rf /"}
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "command_safety")
        self.assertEqual(out.get("decision"), "deny")
        self.assertIsInstance(out.get("reason"), str)
        self.assertTrue(out["reason"].strip())

    def test_command_safety_denies_sudo_without_askpass(self) -> None:
        payload = {"gate": "command_safety", "command": "sudo ls"}
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "command_safety")
        self.assertEqual(out.get("decision"), "deny")
        self.assertIsInstance(out.get("reason"), str)
        self.assertTrue(out["reason"].strip())

    def test_god_file_passes_short_python_snippet(self) -> None:
        payload = {
            "gate": "god_file",
            "filename": "mod.py",
            "content": "def add(a: int, b: int) -> int:\n    return a + b\n",
        }
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "god_file")
        self.assertEqual(out.get("status"), "PASS")

    def test_god_file_rejects_over_400_lines(self) -> None:
        long_content = "\n".join(f"x_{i} = {i}" for i in range(410)) + "\n"
        payload = {
            "gate": "god_file",
            "filename": "god.py",
            "content": long_content,
        }
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertEqual(out.get("gate"), "god_file")
        self.assertEqual(out.get("status"), "REJECT")

    def test_unknown_gate_returns_clean_json(self) -> None:
        payload = {"gate": "nonexistent_gate"}
        proc = _run_provider(json.dumps(payload))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertIsInstance(out.get("reason"), str)
        self.assertTrue(out["reason"].strip())

    def test_malformed_json_exits_cleanly_without_traceback(self) -> None:
        proc = _run_provider("{bad json")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertIsInstance(out.get("reason"), str)
        self.assertTrue(out["reason"].strip())

    def test_missing_argv1_exits_cleanly_without_traceback(self) -> None:
        proc = _run_provider()
        self.assertEqual(proc.returncode, 0, proc.stderr)
        out = _parse_json_stdout(proc)
        self.assertIsInstance(out.get("reason"), str)
        self.assertTrue(out["reason"].strip())


class TestPromptfooProviderDirectImport(unittest.TestCase):
    def test_module_import_and_evaluate(self) -> None:
        from scripts import promptfoo_provider

        handler = getattr(promptfoo_provider, "evaluate_payload", None) or getattr(promptfoo_provider, "handle_request", None)
        self.assertIsNotNone(
            handler,
            "scripts.promptfoo_provider must expose evaluate_payload or handle_request",
        )
        result = handler({"gate": "command_safety", "command": "git status"})
        self.assertEqual(result.get("decision"), "allow")


if __name__ == "__main__":
    unittest.main()
