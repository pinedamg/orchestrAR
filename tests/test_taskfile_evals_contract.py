import json
import unittest
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parent.parent
TASKFILE_PATH = ROOT / "Taskfile.yml"
PROMPTFOO_PATH = ROOT / "promptfoo.yaml"
CI_PATH = ROOT / ".github" / "workflows" / "ci.yml"

DETERMINISTIC_ASSERTION_TYPES = frozenset({"is-json", "javascript", "regex", "not-contains"})
REQUIRED_GATES = frozenset({"contract", "sanitize", "command_safety", "god_file"})


class TestTaskfileContract(unittest.TestCase):
    def test_taskfile_exists_and_valid_version(self) -> None:
        self.assertTrue(TASKFILE_PATH.is_file(), f"Missing {TASKFILE_PATH}")
        data = yaml.safe_load(TASKFILE_PATH.read_text(encoding="utf-8"))
        self.assertIsInstance(data, dict)
        self.assertEqual(str(data.get("version")), "3")

    def test_taskfile_required_tasks_and_verify_deps(self) -> None:
        self.assertTrue(TASKFILE_PATH.is_file(), f"Missing {TASKFILE_PATH}")
        data = yaml.safe_load(TASKFILE_PATH.read_text(encoding="utf-8"))
        tasks = data.get("tasks") or {}
        for name in ("verify", "test", "lint", "ast-gates", "bench", "eval"):
            self.assertIn(name, tasks, f"Missing required task: {name}")

        verify_deps = tasks["verify"].get("deps") or []
        dep_names = {d["task"] if isinstance(d, dict) else d for d in verify_deps}
        for required_dep in ("lint", "ast-gates", "test"):
            self.assertIn(required_dep, dep_names, f"verify.deps missing {required_dep}")

    def test_taskfile_has_python3_fallback_for_uv_and_ruff(self) -> None:
        self.assertTrue(TASKFILE_PATH.is_file(), f"Missing {TASKFILE_PATH}")
        raw = TASKFILE_PATH.read_text(encoding="utf-8")
        self.assertIn("python3", raw)
        self.assertIn("uv", raw)
        self.assertIn("ruff", raw)


class TestPromptfooContract(unittest.TestCase):
    def test_promptfoo_config_provider_and_prompts(self) -> None:
        self.assertTrue(PROMPTFOO_PATH.is_file(), f"Missing {PROMPTFOO_PATH}")
        data = yaml.safe_load(PROMPTFOO_PATH.read_text(encoding="utf-8"))
        self.assertIsInstance(data, dict)
        self.assertEqual(
            data.get("providers"),
            ["exec:python3 scripts/promptfoo_provider.py"],
        )
        self.assertEqual(data.get("prompts"), ["{{payload}}"])

    def test_promptfoo_tests_cover_all_gates_with_deterministic_assertions(self) -> None:
        self.assertTrue(PROMPTFOO_PATH.is_file(), f"Missing {PROMPTFOO_PATH}")
        data = yaml.safe_load(PROMPTFOO_PATH.read_text(encoding="utf-8"))
        tests = data.get("tests")
        self.assertIsInstance(tests, list)
        self.assertGreater(len(tests), 0, "promptfoo.yaml tests must be non-empty")

        seen_gates: set[str] = set()
        for case in tests:
            vars_dict = case.get("vars") or {}
            payload_raw = vars_dict.get("payload", "")
            payload = json.loads(payload_raw) if isinstance(payload_raw, str) else payload_raw
            if isinstance(payload, dict) and "gate" in payload:
                seen_gates.add(payload["gate"])

            assertions = case.get("assert") or []
            self.assertGreater(len(assertions), 0, "Each test case must have assertions")
            for assertion in assertions:
                atype = assertion.get("type")
                self.assertIn(
                    atype,
                    DETERMINISTIC_ASSERTION_TYPES,
                    f"Non-deterministic or unknown assertion type: {atype}",
                )

        self.assertTrue(
            REQUIRED_GATES.issubset(seen_gates),
            f"Missing gates in promptfoo.yaml tests: {REQUIRED_GATES - seen_gates}",
        )


class TestCiWorkflowContract(unittest.TestCase):
    def test_ci_workflow_exists_and_uses_required_actions_without_llm_keys(self) -> None:
        self.assertTrue(CI_PATH.is_file(), f"Missing {CI_PATH}")
        raw = CI_PATH.read_text(encoding="utf-8")
        data = yaml.safe_load(raw)
        self.assertIsInstance(data, dict)

        self.assertNotIn("OPENAI_API_KEY", raw)
        self.assertNotIn("ANTHROPIC_API_KEY", raw)

        jobs = data.get("jobs") or {}
        self.assertGreater(len(jobs), 0, "CI workflow must define at least one job")

        all_uses: list[str] = []
        all_runs: list[str] = []
        for job in jobs.values():
            for step in job.get("steps") or []:
                if "uses" in step:
                    all_uses.append(str(step["uses"]))
                if "run" in step:
                    all_runs.append(str(step["run"]))

        uses_joined = "\n".join(all_uses)
        runs_joined = "\n".join(all_runs)

        self.assertIn("arduino/setup-task", uses_joined)
        self.assertIn("astral-sh/setup-uv", uses_joined)
        self.assertIn("actions/setup-node", uses_joined)
        self.assertIn("task verify", runs_joined)
        self.assertIn("task eval", runs_joined)


if __name__ == "__main__":
    unittest.main()
