#!/usr/bin/env python3
"""Deterministic Unit Test Suite for Benchmark Scripts.

Validates metric delta calculations, markdown rendering, and quality audits
for both Vanilla vs orchestrAR (Layer 1) and E2E Rate Limiter (Layer 2).
"""
import ast
import json
from pathlib import Path
import sys
import tempfile
import unittest

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for d in (REPO_ROOT, SCRIPTS_DIR):
    if str(d) not in sys.path:
        sys.path.insert(0, str(d))

from scripts.benchmark_vanilla_vs_orchestrar import (
    _calc_loc,
    _calc_mccabe,
    _parse_pytest_counts,
    compute_benchmark_deltas,
    render_comparison_markdown,
)
from scripts.benchmark_e2e_layer2 import (
    compute_e2e_deltas,
    render_scorecard_markdown,
)


class TestBenchmarkSuites(unittest.TestCase):
    def test_calc_mccabe_and_loc(self):
        sample_code = """
def simple_func(x):
    if x > 0:
        return 1
    return 0
"""
        avg_cc, max_cc = _calc_mccabe(sample_code)
        self.assertGreaterEqual(avg_cc, 1.0)
        self.assertEqual(max_cc, 2)

        with tempfile.NamedTemporaryFile("w+", suffix=".py", delete=False) as tf:
            tf.write(sample_code)
            tf.flush()
            loc_data = _calc_loc(Path(tf.name))
            self.assertEqual(loc_data["code"], 4)
            self.assertEqual(loc_data["comment"], 0)

    def test_parse_pytest_counts(self):
        output = "==== 10 passed, 2 failed in 0.42s ===="
        passed, failed = _parse_pytest_counts(output)
        self.assertEqual(passed, 10)
        self.assertEqual(failed, 2)

    def test_compute_benchmark_deltas_and_markdown(self):
        baseline = {
            "role": "agy-default",
            "tdd_red_verified": False,
            "tdd_green_verified": True,
            "tests_passed": 4,
            "tests_failed": 0,
            "pass_rate_pct": 100.0,
            "concurrency_tested": False,
            "sweeper_leak_tested": False,
            "method_size_violations": 2,
            "catch_all_violations": 2,
            "avg_cc": 4.5,
            "max_cc": 10,
            "test_to_code_ratio": 0.28,
            "context_window_tokens": 14200,
            "guardrail_validations": 0,
            "observability_dag": "Flat Logs",
            "wall_clock_ms": 1000.0,
        }
        candidate = {
            "role": "orchestrAR",
            "tdd_red_verified": True,
            "tdd_green_verified": True,
            "tests_passed": 10,
            "tests_failed": 0,
            "pass_rate_pct": 100.0,
            "concurrency_tested": True,
            "sweeper_leak_tested": True,
            "method_size_violations": 0,
            "catch_all_violations": 0,
            "avg_cc": 2.5,
            "max_cc": 5,
            "test_to_code_ratio": 1.58,
            "context_window_tokens": 2400,
            "guardrail_validations": 6,
            "observability_dag": "Hierarchical OpenInference DAG",
            "wall_clock_ms": 2000.0,
        }
        deltas = compute_benchmark_deltas(baseline, candidate)
        self.assertIn("tests_passed", deltas)
        self.assertEqual(deltas["tests_passed"]["delta_pct"], 150.0)
        self.assertEqual(deltas["method_size_violations"]["badge"], "[IMPROVED]")
        self.assertEqual(deltas["context_window_tokens"]["badge"], "[IMPROVED]")

        md = render_comparison_markdown(baseline, candidate, deltas)
        self.assertIn("# Empirical Benchmark Scorecard", md)
        self.assertIn("14200 tokens", md)
        self.assertIn("2400 tokens", md)
        self.assertIn("-83.1%", md)

    def test_compute_e2e_deltas_and_markdown(self):
        b_map = {
            "role": "baseline",
            "pass_rate_pct": 100.0,
            "tests_passed": 9,
            "tests_failed": 0,
            "impl_loc_total": 97,
            "impl_loc_code": 81,
            "test_loc_total": 134,
            "loc_ratio_test_to_code": 1.17,
            "method_size_warnings": 0,
            "lint_errors": 0,
            "avg_cyclomatic_complexity": 3.12,
            "max_cyclomatic_complexity": 8,
            "protocol_leaks": 0,
            "tool_calls": 8,
            "wall_clock_ms": 2000.0,
        }
        c_map = {
            "role": "orchestrar",
            "pass_rate_pct": 100.0,
            "tests_passed": 9,
            "tests_failed": 0,
            "impl_loc_total": 112,
            "impl_loc_code": 96,
            "test_loc_total": 134,
            "loc_ratio_test_to_code": 0.99,
            "method_size_warnings": 0,
            "lint_errors": 0,
            "avg_cyclomatic_complexity": 3.0,
            "max_cyclomatic_complexity": 7,
            "protocol_leaks": 0,
            "tool_calls": 8,
            "wall_clock_ms": 2100.0,
        }
        deltas = compute_e2e_deltas(b_map, c_map)
        self.assertEqual(deltas["pass_rate_pct"]["badge"], "[PARITY]")
        self.assertEqual(deltas["max_cyclomatic_complexity"]["badge"], "[IMPROVED]")

        scorecard = render_scorecard_markdown(b_map, c_map, deltas)
        self.assertIn("# End-to-End (E2E) Layer 2 Code Quality & Deliverable Benchmark", scorecard)
        self.assertIn("baseline (Baseline)", scorecard)
        self.assertIn("orchestrar (Candidate)", scorecard)


if __name__ == "__main__":
    unittest.main()
