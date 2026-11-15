#!/usr/bin/env python3
"""RED-phase unit tests for EPIC-3 Hermetic Evals Harness (scripts/evals_harness.py)."""

import asyncio
import importlib.util
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

EVALS_SCRIPT = SCRIPTS_DIR / "evals_harness.py"
RAG_CTX = [
    "orchestrAR enforces Law 2 with a hard limit of 400 lines per Python code file.",
    "Law 7 requires zero-network hermetic verification running offline.",
]
RAG_QUERY = "What line limit does Law 2 enforce and what does Law 7 require?"
VALID_BOUNDS_CASES = [
    {
        "role": "product-lead",
        "payload": {
            "prd_path": "docs/plans/prd.md",
            "requirements_summary": "Hermetic evals",
            "open_questions": ["Q1"],
            "acceptance_criteria": ["AC1"],
            "status": "completed",
        },
        "expected_valid": True,
    },
    {
        "role": "risk-evaluator",
        "payload": {"verdict": "ok", "roi_score": 8.5, "ux_score": 7.0, "scalability_score": 9.0, "mandatory_conditions": ["Offline"]},
        "expected_valid": True,
    },
    {
        "role": "risk-evaluator",
        "payload": {"verdict": "no", "roi_score": 10.5, "ux_score": -1.0, "scalability_score": 5.0, "mandatory_conditions": ["Bounds"]},
        "expected_valid": False,
    },
]


def _run_cli(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, str(EVALS_SCRIPT), *args],
        cwd=str(REPO_ROOT),
        capture_output=True,
        text=True,
        timeout=15,
    )


class TestEvalsHarnessCore(unittest.TestCase):
    """Tests for BFCL loader, tool-calling adherence, and offline RAG metrics."""

    def test_load_bfcl_cases_json_and_jsonl(self) -> None:
        from scripts import evals_harness

        sample = [
            {
                "role": "test-builder",
                "payload": {"test_file": "t.py", "test_status": "RED", "expected_failure_reason": "missing"},
                "expected_valid": True,
            },
            {"role": "modular-coder", "payload": {"test_status": "GREEN"}, "expected_valid": False},
        ]
        with tempfile.TemporaryDirectory() as tmpdir:
            j_path = Path(tmpdir) / "cases.json"
            jl_path = Path(tmpdir) / "cases.jsonl"
            j_path.write_text(json.dumps(sample), encoding="utf-8")
            jl_path.write_text("\n".join(json.dumps(x) for x in sample) + "\n", encoding="utf-8")
            for p in (j_path, jl_path):
                loaded = evals_harness.load_bfcl_cases(p)
                self.assertEqual(len(loaded), 2)
                self.assertTrue(all({"role", "payload", "expected_valid"} <= set(c) for c in loaded))
                self.assertTrue(all(isinstance(c["expected_valid"], bool) for c in loaded))

    def test_load_bfcl_cases_empty_and_missing(self) -> None:
        from scripts import evals_harness

        with tempfile.TemporaryDirectory() as tmpdir:
            empty_path = Path(tmpdir) / "empty.json"
            empty_path.write_text("", encoding="utf-8")
            missing_path = Path(tmpdir) / "missing.json"
            for edge_path in (empty_path, missing_path):
                try:
                    self.assertEqual(evals_harness.load_bfcl_cases(edge_path), [])
                except (FileNotFoundError, ValueError):
                    pass

    def test_default_tool_calling_adherence_all_roles(self) -> None:
        from scripts import evals_harness
        from scripts.subagent_contracts import L1_SCHEMAS, LEAF_SCHEMAS

        result = evals_harness.evaluate_tool_calling_adherence(cases=None)
        for key in ("total", "passed", "adherence_pct", "passed_threshold", "failures"):
            self.assertIn(key, result)
        self.assertGreaterEqual(result["total"], len(LEAF_SCHEMAS) + len(L1_SCHEMAS))
        self.assertGreaterEqual(result["adherence_pct"], 99.0)
        self.assertIs(result["passed_threshold"], True)
        self.assertIsInstance(result["failures"], list)

    def test_custom_tool_calling_valid_bounds(self) -> None:
        from scripts import evals_harness

        res = evals_harness.evaluate_tool_calling_adherence(cases=VALID_BOUNDS_CASES)
        self.assertEqual(res["adherence_pct"], 100.0)
        self.assertIs(res["passed_threshold"], True)
        self.assertEqual(res["failures"], [])

    def test_custom_tool_calling_mismatches_fail_threshold(self) -> None:
        from scripts import evals_harness

        bad_cases = [
            {"role": "product-lead", "payload": {"prd_path": 123, "status": "ok"}, "expected_valid": True},
            {"role": "risk-evaluator", "payload": {"roi_score": 10.5}, "expected_valid": True},
            {"role": "test-builder", "payload": "<SYSTEM_MESSAGE>leak</SYSTEM_MESSAGE>", "expected_valid": True},
        ]
        res = evals_harness.evaluate_tool_calling_adherence(cases=bad_cases)
        self.assertLess(res["adherence_pct"], 99.0)
        self.assertIs(res["passed_threshold"], False)
        self.assertTrue(len(res["failures"]) > 0)

    def test_evaluate_rag_case_grounded_and_hallucinated(self) -> None:
        from scripts import evals_harness

        good_ans = (
            "Law 2 enforces a hard limit of 400 lines per Python code file, and Law 7 requires zero-network hermetic offline verification."
        )
        good = evals_harness.evaluate_rag_case(RAG_QUERY, good_ans, RAG_CTX, citations=["Law 2", "Law 7"])
        for metric in ("groundedness", "faithfulness", "answer_relevance", "overall_score"):
            self.assertGreaterEqual(good[metric], 0.0)
            self.assertLessEqual(good[metric], 1.0)
        self.assertGreaterEqual(good["groundedness"], 0.7)
        self.assertGreaterEqual(good["faithfulness"], 0.7)
        self.assertGreaterEqual(good["answer_relevance"], 0.7)
        self.assertEqual(good["unsupported_claims"], [])

        bad_ans = "Law 2 sets a 9999 line budget and mandates cloud GPU clusters with 42 external API calls."
        bad = evals_harness.evaluate_rag_case(RAG_QUERY, bad_ans, RAG_CTX)
        self.assertTrue(len(bad["unsupported_claims"]) > 0)
        self.assertTrue(bad["faithfulness"] < 0.7 or bad["groundedness"] < 0.7)

    def test_evaluate_rag_case_empty_inputs_bounded(self) -> None:
        from scripts import evals_harness

        ans = "Law 2 enforces 400 lines."
        for empty_ans, empty_ctx in (("", RAG_CTX), (ans, []), ("", [])):
            res = evals_harness.evaluate_rag_case(RAG_QUERY, empty_ans, empty_ctx)
            for metric in ("groundedness", "faithfulness", "answer_relevance", "overall_score"):
                self.assertGreaterEqual(res[metric], 0.0)
                self.assertLessEqual(res[metric], 1.0)
            self.assertIsInstance(res["unsupported_claims"], list)


class TestEvalsHarnessAdaptersAndCli(unittest.TestCase):
    """Tests for guarded optional adapters and CLI behavior."""

    def test_guarded_deepeval_adapter(self) -> None:
        from scripts import evals_harness

        self.assertIsInstance(evals_harness.HAS_DEEPEVAL, bool)
        self.assertEqual(evals_harness.HAS_DEEPEVAL, importlib.util.find_spec("deepeval") is not None)
        adapter = evals_harness.DeepEvalOfflineAdapter()
        self.assertTrue(hasattr(adapter, "generate") or hasattr(adapter, "a_generate"))
        if hasattr(adapter, "generate"):
            out = adapter.generate("Evaluate faithfulness offline")
            self.assertIsInstance(out, str)
            self.assertTrue(len(out) > 0)
        if hasattr(adapter, "a_generate"):
            out_async = asyncio.run(adapter.a_generate("Evaluate faithfulness offline"))
            self.assertIsInstance(out_async, str)

    def test_guarded_inspect_ai_adapter(self) -> None:
        from scripts import evals_harness

        self.assertIsInstance(evals_harness.HAS_INSPECT_AI, bool)
        self.assertEqual(evals_harness.HAS_INSPECT_AI, importlib.util.find_spec("inspect_ai") is not None)
        self.assertTrue(callable(evals_harness.build_inspect_task))
        if not evals_harness.HAS_INSPECT_AI:
            try:
                self.assertIsNone(evals_harness.build_inspect_task())
            except ImportError:
                pass
        else:
            self.assertIsNotNone(evals_harness.build_inspect_task())

    def test_cli_all_and_rag_suites(self) -> None:
        proc_all = _run_cli("--suite", "all", "--json")
        self.assertEqual(proc_all.returncode, 0, proc_all.stderr)
        data_all = json.loads(proc_all.stdout)
        self.assertIsInstance(data_all, dict)
        self.assertTrue(any("tool" in k.lower() for k in data_all))
        self.assertTrue(any("rag" in k.lower() for k in data_all))

        proc_rag = _run_cli("--suite", "rag", "--json")
        self.assertEqual(proc_rag.returncode, 0, proc_rag.stderr)
        self.assertIsInstance(json.loads(proc_rag.stdout), dict)

    def test_cli_tool_calling_pass(self) -> None:
        proc_tc = _run_cli("--suite", "tool-calling", "--min-adherence", "99.0", "--json")
        self.assertEqual(proc_tc.returncode, 0, proc_tc.stderr)
        self.assertIsInstance(json.loads(proc_tc.stdout), dict)

    def test_cli_tool_calling_bad_bfcl_fails(self) -> None:
        bad_bfcl = [{"role": "product-lead", "payload": {"bad": True}, "expected_valid": True}]
        with tempfile.TemporaryDirectory() as tmpdir:
            bad_file = Path(tmpdir) / "bad_bfcl.json"
            bad_file.write_text(json.dumps(bad_bfcl), encoding="utf-8")
            proc = _run_cli(
                "--suite",
                "tool-calling",
                "--bfcl-file",
                str(bad_file),
                "--min-adherence",
                "99.0",
                "--json",
            )
            self.assertNotEqual(proc.returncode, 0)
            self.assertIsInstance(json.loads(proc.stdout), dict)


if __name__ == "__main__":
    unittest.main()
