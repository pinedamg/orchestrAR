#!/usr/bin/env python3
"""Hermetic TDD RED tests for EPIC 1-4 live runtime wiring & packaging alignment."""

import ast
import json
import os
import re
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for _p in (str(REPO_ROOT), str(SCRIPTS_DIR)):
    if _p not in sys.path:
        sys.path.insert(0, _p)

GATE_RUNNER = SCRIPTS_DIR / "gate_runner.py"
SUBAGENT_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"
INSTALL_SYMLINKS = SCRIPTS_DIR / "install_symlinks.py"
AMBIGUOUS_TEXT = "Please improve and clean up things in the module somehow"


def _run_hook(script: Path, flag: str, payload: dict, env: dict[str, str]) -> dict:
    proc = subprocess.run(
        [sys.executable, str(script), flag],
        input=json.dumps(payload),
        capture_output=True,
        text=True,
        env=env,
        cwd=str(REPO_ROOT),
        check=False,
    )
    if proc.returncode != 0:
        raise AssertionError(f"{script.name} {flag} failed ({proc.returncode}): {proc.stderr or proc.stdout}")
    lines = [ln for ln in proc.stdout.strip().splitlines() if ln.strip()]
    return json.loads(lines[-1]) if lines else {}


class TestLiveGateGrillMeWiring(unittest.TestCase):
    """Verify gate_runner.py and subagent_lifecycle_gate.py wire grill_me_gate."""

    def setUp(self) -> None:
        self._tmpdir = tempfile.TemporaryDirectory()
        tmp = Path(self._tmpdir.name)
        self.db_path = tmp / "harness.db"
        self.state_file = tmp / "subagent_state.json"
        self.base_env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.db_path),
            "HARNESS_TELEMETRY_DB": str(tmp / "telemetry.db"),
            "SUBAGENT_STATE_FILE": str(self.state_file),
            "ORCHESTRAR_MODE": "interactive",
            "SKIP_TDD_RED_LOCK": "1",
            "EXTERNAL_AGENT_MANAGED": "0",
        }

    def tearDown(self) -> None:
        self._tmpdir.cleanup()

    def test_gate_runner_blocks_ambiguous_prompt_keys_on_scripts_and_plans(self) -> None:
        for key in ("Prompt", "prompt", "task", "description", "user_prompt"):
            payload = {
                "toolCall": {
                    "name": "write_to_file",
                    "args": {"TargetFile": "scripts/demo_target.py", "CodeContent": "VALUE = 1\n", key: AMBIGUOUS_TEXT},
                }
            }
            res = _run_hook(GATE_RUNNER, "--pre", payload, self.base_env)
            self.assertEqual(res.get("decision"), "deny", f"Expected deny for key={key}: {res}")
            self.assertIn("grill-me", res.get("reason", "").lower(), res)

        plan_payload = {
            "toolCall": {
                "name": "edit_file",
                "args": {
                    "TargetFile": "docs/plans/demo_plan.md",
                    "TargetContent": "a",
                    "ReplacementContent": "b",
                    "prompt": AMBIGUOUS_TEXT,
                },
            }
        }
        plan_res = _run_hook(GATE_RUNNER, "--pre", plan_payload, self.base_env)
        self.assertEqual(plan_res.get("decision"), "deny", plan_res)
        self.assertIn("grill-me", plan_res.get("reason", "").lower(), plan_res)

    def test_gate_runner_allows_routine_code_writes_without_prompt_keys(self) -> None:
        write_payload = {
            "toolCall": {
                "name": "write_to_file",
                "args": {"TargetFile": "scripts/demo_target.py", "CodeContent": "def ok():\n    return 1\n"},
            }
        }
        res_write = _run_hook(GATE_RUNNER, "--pre", write_payload, self.base_env)
        self.assertEqual(res_write.get("decision"), "allow", res_write)

        edit_payload = {
            "toolCall": {
                "name": "edit_file",
                "args": {"TargetFile": "scripts/payload_utils.py", "TargetContent": "def ", "ReplacementContent": "def "},
            }
        }
        res_edit = _run_hook(GATE_RUNNER, "--pre", edit_payload, self.base_env)
        self.assertEqual(res_edit.get("decision"), "allow", res_edit)

    def test_gate_runner_allows_autonomous_mode_and_wal_resolution(self) -> None:
        from scripts.grill_me_gate import record_grill_me_resolution

        payload = {
            "conversationId": "sess-grill-1",
            "toolCall": {
                "name": "write_to_file",
                "args": {"TargetFile": "scripts/demo_target.py", "CodeContent": "VALUE = 1\n", "Prompt": AMBIGUOUS_TEXT},
            },
        }
        auto_res = _run_hook(GATE_RUNNER, "--pre", payload, {**self.base_env, "ORCHESTRAR_MODE": "autonomous"})
        self.assertEqual(auto_res.get("decision"), "allow", auto_res)

        record_grill_me_resolution(AMBIGUOUS_TEXT, "sess-grill-1", 0.9, {"scope": "scripts/demo_target.py"}, db_path=self.db_path)
        resolved_res = _run_hook(GATE_RUNNER, "--pre", payload, self.base_env)
        self.assertEqual(resolved_res.get("decision"), "allow", resolved_res)

    def test_subagent_spawn_blocks_ambiguous_prompts_for_code_and_product_leads(self) -> None:
        for role in ("code-engineer", "product-lead"):
            for key in ("Prompt", "prompt", "task", "description", "user_prompt"):
                payload = {
                    "callerRole": "orchestrar",
                    "conversationId": f"conv-{role}-{key}",
                    "toolCall": {"name": "invoke_subagent", "args": {"Subagents": [{"TypeName": role, key: AMBIGUOUS_TEXT}]}},
                }
                res = _run_hook(SUBAGENT_GATE, "--pre-tool-spawn", payload, self.base_env)
                self.assertEqual(res.get("decision"), "deny", f"Expected deny for {role} {key}: {res}")
                self.assertIn("grill-me", res.get("reason", "").lower(), res)

    def test_subagent_spawn_allows_clear_prompts_and_autonomous_mode(self) -> None:
        clear_cases = [
            ("code-engineer", "Update scripts/sample.py to return JSON status 200 and verify unittest assertions pass."),
            ("product-lead", "Write docs/plans/sample_prd.md with acceptance criteria and verify schema tests pass."),
        ]
        for idx, (role, prompt_text) in enumerate(clear_cases):
            payload = {
                "callerRole": "orchestrar",
                "conversationId": f"conv-clear-{idx}",
                "toolCall": {"name": "invoke_subagent", "args": {"Subagents": [{"TypeName": role, "Prompt": prompt_text}]}},
            }
            res = _run_hook(SUBAGENT_GATE, "--pre-tool-spawn", payload, self.base_env)
            self.assertEqual(res.get("decision"), "allow", res)

        auto_payload = {
            "callerRole": "orchestrar",
            "conversationId": "conv-auto-1",
            "toolCall": {"name": "invoke_subagent", "args": {"Subagents": [{"TypeName": "product-lead", "Prompt": AMBIGUOUS_TEXT}]}},
        }
        auto_res = _run_hook(SUBAGENT_GATE, "--pre-tool-spawn", auto_payload, {**self.base_env, "ORCHESTRAR_MODE": "autonomous"})
        self.assertEqual(auto_res.get("decision"), "allow", auto_res)


class TestConfigPackagingAndFastPath(unittest.TestCase):
    """Verify packaging, Makefile, lefthook, install_symlinks, and fast-path bridge."""

    def test_pyproject_setuptools_packages_aligned(self) -> None:
        text = (REPO_ROOT / "pyproject.toml").read_text(encoding="utf-8")
        section = re.search(r"\[tool\.setuptools\](.*?)(?:\n\[|\Z)", text, re.DOTALL)
        self.assertIsNotNone(section, "Missing [tool.setuptools] section")
        pkg_match = re.search(r"packages\s*=\s*(\[[^\]]*\])", section.group(1), re.DOTALL)
        self.assertIsNotNone(pkg_match, "Missing packages list in [tool.setuptools]")
        packages = ast.literal_eval(pkg_match.group(1))
        for expected in ("scripts", "orchestrar", "orchestrar.core"):
            self.assertIn(expected, packages)

    def test_makefile_target_dir_and_eval_targets(self) -> None:
        text = (REPO_ROOT / "Makefile").read_text(encoding="utf-8")
        self.assertRegex(text, r"(?m)^TARGET_DIR\s*\?=\s*\$\(HOME\)/\.agents\s*$")
        for target in ("eval-harness", "eval-security", "evals", "verify"):
            self.assertRegex(text, rf"(?m)^{re.escape(target)}\s*:")
        test_full_line = re.search(r"(?m)^test-full\s*:.*$", text)
        verify_line = re.search(r"(?m)^verify\s*:.*$", text)
        self.assertIsNotNone(test_full_line)
        self.assertIsNotNone(verify_line)
        self.assertIn("evals", test_full_line.group(0))
        self.assertIn("evals", verify_line.group(0))

    def test_lefthook_fallback_invokes_epic3_evals_in_both_hooks(self) -> None:
        text = (REPO_ROOT / "lefthook.yml").read_text(encoding="utf-8")
        pre_commit_match = re.search(r"(?m)^pre-commit:\n(.*?)(?=^pre-push:\n|\Z)", text, re.DOTALL)
        pre_push_match = re.search(r"(?m)^pre-push:\n(.*)\Z", text, re.DOTALL)
        self.assertIsNotNone(pre_commit_match)
        self.assertIsNotNone(pre_push_match)
        for name, block in (("pre-commit", pre_commit_match.group(1)), ("pre-push", pre_push_match.group(1))):
            self.assertIn("scripts/evals_harness.py --suite all --json", block, f"Missing evals_harness fallback in {name}")
            self.assertIn("scripts/security_evals.py --json", block, f"Missing security_evals fallback in {name}")

    def test_install_symlinks_target_and_optional_gemini_config(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            repo, target, gemini_cfg = root / "repo", root / "target", root / "gemini_cfg"
            repo.mkdir()
            for d in ("scripts", "agents", "rules", "skills"):
                (repo / d).mkdir()
                (repo / d / "sample.txt").write_text("ok\n", encoding="utf-8")
            (repo / "hooks.json").write_text("{}\n", encoding="utf-8")

            proc = subprocess.run(
                [sys.executable, str(INSTALL_SYMLINKS), "--repo", str(repo), "--target", str(target), "--gemini-config", str(gemini_cfg)],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(proc.returncode, 0, proc.stderr or proc.stdout)
            for item in ("scripts", "agents", "rules", "skills", "hooks.json"):
                dst = target / item
                self.assertTrue(dst.is_symlink(), f"{item} must be symlinked to target")
                self.assertEqual(dst.resolve(), (repo / item).resolve())
            self.assertTrue(gemini_cfg.exists() and any(gemini_cfg.iterdir()), "Expected --gemini-config directory to be synced")

    def test_fast_path_gateway_bridges_zero_token_doctor_and_plans(self) -> None:
        from orchestrar.core.heuristics_gateway import ZeroTokenGateway
        from scripts.fast_path_gateway import match_fast_path

        with tempfile.TemporaryDirectory() as tmp:
            db_path = Path(tmp) / "harness.db"
            orig_evaluate = ZeroTokenGateway.evaluate
            with patch.object(ZeroTokenGateway, "evaluate", autospec=True, side_effect=orig_evaluate) as spy_eval:
                for cmd in ("doctor", "plans"):
                    res = match_fast_path(cmd, db_path=db_path)
                    self.assertTrue(res.get("matched"), f"Expected fast-path match for {cmd!r}: {res}")
                    self.assertEqual(res.get("tokens_used"), 0, res)
                    self.assertEqual(res.get("exit_code"), 0, res)
                    self.assertTrue(str(res.get("output", "")).strip(), res)
                self.assertGreaterEqual(spy_eval.call_count, 2)


if __name__ == "__main__":
    unittest.main()
