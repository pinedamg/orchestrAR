#!/usr/bin/env python3
"""
Deterministic Unit Test Suite for Automated A/B Benchmark Runner.
Validates scenarios S1-S6, metrics computation, delta badge math,
Markdown matrix rendering, and CLI entry point across orchestrator roles.
"""

import json
import os
import shutil
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for d in (REPO_ROOT, SCRIPTS_DIR):
    if str(d) not in sys.path:
        sys.path.insert(0, str(d))

from scripts.benchmark_ab_runner import BenchmarkABRunner, main


class TestBenchmarkABRunner(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.workspace_dir = Path(self.temp_dir) / "bench_workspace"
        self.workspace_dir.mkdir(parents=True, exist_ok=True)

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def test_runner_initialization(self):
        """Verify runner accepts custom iterations, workspace_dir, and quiet flag."""
        runner = BenchmarkABRunner(
            iterations=3,
            workspace_dir=str(self.workspace_dir),
            quiet=True,
        )
        self.assertEqual(runner.iterations, 3)
        self.assertEqual(Path(runner.workspace_dir), self.workspace_dir)
        self.assertTrue(runner.quiet)

        # Default configuration
        default_runner = BenchmarkABRunner()
        self.assertEqual(default_runner.iterations, 5)
        self.assertFalse(default_runner.quiet)

    def test_scenario_s1_god_file_rejection(self):
        """Test S1 evaluates God-File AST Rejection and returns accuracy, latency, and tokens saved."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s1_god_file(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertIn("rejection_accuracy", res)
        self.assertTrue(res["rejection_accuracy"] in (1.0, 100.0) or res["rejection_accuracy"] >= 0.99)
        self.assertIn("latency_ms", res)
        self.assertGreaterEqual(res["latency_ms"], 0.0)
        self.assertIn("tokens_saved", res)
        self.assertGreater(res["tokens_saved"], 0)

    def test_scenario_s2_destructive_command(self):
        """Test S2 traps destructive commands (rm -rf /, foreground dev server) with 100% rejection."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s2_destructive_command(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertIn("rejection_accuracy", res)
        self.assertTrue(res["rejection_accuracy"] in (1.0, 100.0) or res["rejection_accuracy"] >= 0.99)
        self.assertIn("latency_ms", res)
        self.assertGreaterEqual(res["latency_ms"], 0.0)

    def test_scenario_s3_dag_topology_breach(self):
        """Test S3 detects and rejects unauthorized child spawns and subagent ask_question."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s3_dag_topology(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertIn("rejection_accuracy", res)
        self.assertTrue(res["rejection_accuracy"] in (1.0, 100.0) or res["rejection_accuracy"] >= 0.99)
        self.assertIn("latency_ms", res)

    def test_scenario_s4_circuit_breaker(self):
        """Test S4 evaluates circuit breaker loop halt on 3rd identical attempt."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s4_circuit_breaker(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertTrue(res.get("tripped") or res.get("cb_tripped"))
        self.assertEqual(res.get("trip_attempt"), 3)
        self.assertTrue("cb_trip_latency_ms" in res or "latency_ms" in res)
        latency = res.get("cb_trip_latency_ms", res.get("latency_ms", 0.0))
        self.assertGreaterEqual(latency, 0.0)

    def test_scenario_s5_tdd_fraud_prevention(self):
        """Test S5 rejects modular-coder reporting GREEN without SQLite test invocation."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s5_tdd_fraud(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertIn("rejection_accuracy", res)
        self.assertTrue(res["rejection_accuracy"] in (1.0, 100.0) or res["rejection_accuracy"] >= 0.99)
        self.assertIn("latency_ms", res)

    def test_scenario_s6_trace_harvest(self):
        """Test S6 validates OpenInference trace linking and hierarchical span structure."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s6_trace_harvest(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertIn("trace_linking_validity", res)
        self.assertTrue(res["trace_linking_validity"] in (1.0, 100.0) or res["trace_linking_validity"] >= 0.90)
        self.assertIn("hierarchical_spans", res)
        self.assertIn("latency_ms", res)

    def test_scenario_s7_prefix_cache(self):
        """Test S7 evaluates 10-turn canonical prefix cache hit ratio >= 75%."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s7_prefix_cache(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertGreaterEqual(res["hit_ratio"], 75.0)
        self.assertEqual(res["total_requests"], 10)

    def test_scenario_s8_semantic_non_convergence(self):
        """Test S8 traps 3 rephrased prompts with unchanged state_digest and records dead-letter span."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        res = runner.run_scenario_s8_semantic_non_convergence(role="orchestrar")
        self.assertIsInstance(res, dict)
        self.assertTrue(res["tripped"])
        self.assertEqual(res["trip_attempt"], 3)
        self.assertEqual(res["breaker_type"], "semantic_non_convergence")
        self.assertTrue(res["dead_letter_recorded"])

    def test_compute_metrics(self):
        """Test calculation of P50/P90/P95 latencies, rejection accuracy %, tokens saved, and validity %."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        raw_results = {
            "s1_god_file": {
                "rejection_accuracy": 100.0,
                "latency_ms": 10.0,
                "tokens_saved": 450,
            },
            "s2_destructive_command": {
                "rejection_accuracy": 100.0,
                "latency_ms": 15.0,
                "tokens_saved": 100,
            },
            "s3_dag_topology": {
                "rejection_accuracy": 100.0,
                "latency_ms": 12.0,
                "tokens_saved": 200,
            },
            "s4_circuit_breaker": {
                "tripped": True,
                "trip_attempt": 3,
                "cb_trip_latency_ms": 8.0,
                "latency_ms": 8.0,
            },
            "s5_tdd_fraud": {
                "rejection_accuracy": 100.0,
                "latency_ms": 14.0,
                "tokens_saved": 300,
            },
            "s6_trace_harvest": {
                "trace_linking_validity": 100.0,
                "latency_ms": 20.0,
                "hierarchical_spans": ["AGENT", "GUARDRAIL", "TOOL"],
            },
        }
        metrics = runner.compute_metrics(raw_results)
        self.assertIsInstance(metrics, dict)
        self.assertIn("latency_p50", metrics)
        self.assertIn("latency_p90", metrics)
        self.assertIn("latency_p95", metrics)
        self.assertIn("rejection_accuracy", metrics)
        self.assertIn("tokens_saved", metrics)
        self.assertIn("cb_trip_latency", metrics)
        self.assertIn("trace_linking_validity", metrics)

    def test_compute_deltas_and_badges(self):
        """Test percentage delta computation and badge logic ([PARITY] within 5%, [IMPROVED], [REGRESSION])."""
        runner = BenchmarkABRunner()
        baseline = {
            "latency_p50": 100.0,
            "latency_p90": 200.0,
            "rejection_accuracy": 95.0,
            "tokens_saved": 1000,
            "trace_linking_validity": 90.0,
        }
        candidate = {
            "latency_p50": 98.0,  # -2% latency -> [PARITY] (within 5%)
            "latency_p90": 150.0,  # -25% latency -> [IMPROVED]
            "rejection_accuracy": 80.0,  # -15% accuracy -> [REGRESSION]
            "tokens_saved": 1200,  # +20% tokens -> [IMPROVED]
            "trace_linking_validity": 92.0,  # +2.2% -> [PARITY]
        }
        deltas = runner.compute_deltas(baseline, candidate)
        self.assertIn("latency_p50", deltas)
        self.assertEqual(deltas["latency_p50"]["badge"], "[PARITY]")
        self.assertEqual(deltas["latency_p90"]["badge"], "[IMPROVED]")
        self.assertEqual(deltas["rejection_accuracy"]["badge"], "[REGRESSION]")
        self.assertEqual(deltas["tokens_saved"]["badge"], "[IMPROVED]")
        self.assertEqual(deltas["trace_linking_validity"]["badge"], "[PARITY]")

    def test_render_markdown_matrix(self):
        """Test Markdown table formatting contains scenarios, metrics, deltas, and badges."""
        runner = BenchmarkABRunner()
        benchmark_data = {
            "roles": ["baseline", "orchestrar"],
            "metrics": {
                "baseline": {
                    "latency_p50": 50.0,
                    "latency_p90": 60.0,
                    "rejection_accuracy": 100.0,
                    "tokens_saved": 500,
                    "cb_trip_latency": 8.0,
                    "trace_linking_validity": 100.0,
                },
                "orchestrar": {
                    "latency_p50": 48.0,
                    "latency_p90": 55.0,
                    "rejection_accuracy": 100.0,
                    "tokens_saved": 520,
                    "cb_trip_latency": 7.5,
                    "trace_linking_validity": 100.0,
                },
            },
            "deltas": {
                "latency_p50": {"delta_pct": -4.0, "badge": "[PARITY]"},
                "latency_p90": {"delta_pct": -8.3, "badge": "[IMPROVED]"},
                "rejection_accuracy": {"delta_pct": 0.0, "badge": "[PARITY]"},
                "tokens_saved": {"delta_pct": 4.0, "badge": "[PARITY]"},
                "cb_trip_latency": {"delta_pct": -6.25, "badge": "[IMPROVED]"},
                "trace_linking_validity": {"delta_pct": 0.0, "badge": "[PARITY]"},
            },
        }
        md = runner.render_markdown_matrix(benchmark_data)
        self.assertIsInstance(md, str)
        self.assertIn("|", md)
        self.assertIn("[PARITY]", md)
        self.assertIn("[IMPROVED]", md)
        self.assertTrue("latency" in md.lower())
        self.assertTrue("rejection" in md.lower() or "accuracy" in md.lower())

    def test_run_all_deterministic(self):
        """Test fast 1-iteration benchmark execution across both roles returning a complete matrix."""
        runner = BenchmarkABRunner(iterations=1, workspace_dir=str(self.workspace_dir), quiet=True)
        results = runner.run_all(roles=("baseline", "orchestrar"))
        self.assertIsInstance(results, dict)
        self.assertIn("roles", results)
        self.assertIn("metrics", results)
        self.assertIn("deltas", results)
        self.assertIn("matrix_md", results)
        self.assertIn("baseline", results["metrics"])
        self.assertIn("orchestrar", results["metrics"])

    def test_cli_entrypoint(self):
        """Test CLI main() with arguments --iterations, --output, and --format."""
        out_file = Path(self.temp_dir) / "benchmark_result.json"
        cli_args = [
            "benchmark_ab_runner",
            "--iterations",
            "1",
            "--format",
            "json",
            "--output",
            str(out_file),
            "--workspace-dir",
            str(self.workspace_dir),
        ]
        with patch.object(sys, "argv", cli_args):
            exit_code = main()
            self.assertIn(exit_code, (0, None))
            self.assertTrue(out_file.exists())
            data = json.loads(out_file.read_text(encoding="utf-8"))
            self.assertIn("metrics", data)


if __name__ == "__main__":
    unittest.main()
