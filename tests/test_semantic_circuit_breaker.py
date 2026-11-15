#!/usr/bin/env python3
"""Unit tests for EPIC-4 Semantic Non-Convergence Circuit Breaker (TDD RED)."""

import json
import shutil
import sys
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for d in (REPO_ROOT, SCRIPTS_DIR):
    if str(d) not in sys.path:
        sys.path.insert(0, str(d))

from semantic_circuit_breaker import SemanticCircuitBreaker

try:
    from semantic_circuit_breaker import compute_shingle_similarity
except ImportError:
    compute_shingle_similarity = None


class TestComputeShingleSimilarity(unittest.TestCase):
    """Validates zero-network 3-shingle Jaccard similarity boundaries."""

    def test_empty_string_edge_cases(self):
        self.assertIsNotNone(compute_shingle_similarity, "compute_shingle_similarity not implemented")
        self.assertEqual(compute_shingle_similarity("", "", k=3), 1.0)
        self.assertEqual(compute_shingle_similarity("non empty prompt", "", k=3), 0.0)
        self.assertEqual(compute_shingle_similarity("", "non empty prompt", k=3), 0.0)

    def test_unrelated_vs_rephrased_prompts(self):
        self.assertIsNotNone(compute_shingle_similarity, "compute_shingle_similarity not implemented")
        unrelated_a = "fix database timeout error in telemetry manager"
        unrelated_b = "deploy react frontend application onto kubernetes cluster"
        self.assertLess(compute_shingle_similarity(unrelated_a, unrelated_b, k=3), 0.2)

        rephrased_a = "fix database timeout error in telemetry manager module now"
        rephrased_b = "please fix database timeout error in telemetry manager module now"
        self.assertGreaterEqual(compute_shingle_similarity(rephrased_a, rephrased_b, k=3), 0.80)


class TestSemanticCircuitBreakerEpic4(unittest.TestCase):
    """Validates repetitive_prompt, redundant_tool_call, semantic_non_convergence, and persistence."""

    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.db_path = Path(self.temp_dir) / "cb_epic4.db"
        self.cb = SemanticCircuitBreaker(db_path=self.db_path, max_consecutive_failures=2)

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def test_repetitive_prompt_trips_on_third_attempt(self):
        self.assertTrue(hasattr(self.cb, "evaluate_progress"), "evaluate_progress not implemented")
        prompt = "Fix failing authentication middleware in auth_handler.py"
        r1 = self.cb.evaluate_progress("sess-rep", prompt, state_digest="s1", tool_sig="edit:a1")
        r2 = self.cb.evaluate_progress("sess-rep", prompt, state_digest="s2", tool_sig="edit:a2")
        r3 = self.cb.evaluate_progress("sess-rep", prompt, state_digest="s3", tool_sig="edit:a3")

        self.assertTrue(r1["allowed"])
        self.assertFalse(r1["tripped"])
        self.assertTrue(r2["allowed"])
        self.assertFalse(r2["tripped"])
        self.assertFalse(r3["allowed"])
        self.assertTrue(r3["tripped"])
        self.assertEqual(r3.get("breaker_type"), "repetitive_prompt")

    def test_redundant_tool_call_trips_on_third_attempt(self):
        self.assertTrue(hasattr(self.cb, "evaluate_progress"), "evaluate_progress not implemented")
        prompts = [
            "Check failing unit tests inside authentication package",
            "Investigate database locking issues during migration step",
            "Validate lint rules across telemetry scripts directory",
        ]
        r1 = self.cb.evaluate_progress("sess-tool", prompts[0], state_digest="d1", tool_sig="run_command:pytest")
        r2 = self.cb.evaluate_progress("sess-tool", prompts[1], state_digest="d2", tool_sig="run_command:pytest")
        r3 = self.cb.evaluate_progress("sess-tool", prompts[2], state_digest="d3", tool_sig="run_command:pytest")

        self.assertTrue(r1["allowed"])
        self.assertTrue(r2["allowed"])
        self.assertFalse(r3["allowed"])
        self.assertTrue(r3["tripped"])
        self.assertEqual(r3.get("breaker_type"), "redundant_tool_call")

    def test_semantic_non_convergence_trips_and_persists_dead_letter(self):
        self.assertTrue(hasattr(self.cb, "evaluate_progress"), "evaluate_progress not implemented")
        p1 = "fix database timeout error inside the telemetry manager sqlite connection pool handler"
        p2 = "please fix database timeout error inside the telemetry manager sqlite connection pool handler"
        p3 = "please fix database timeout error inside the telemetry manager sqlite connection pool handler immediately"

        r1 = self.cb.evaluate_progress("sess-sem", p1, state_digest="digest-unchanged", tool_sig="tool:1")
        r2 = self.cb.evaluate_progress("sess-sem", p2, state_digest="digest-unchanged", tool_sig="tool:2")
        r3 = self.cb.evaluate_progress("sess-sem", p3, state_digest="digest-unchanged", tool_sig="tool:3")

        self.assertTrue(r1["allowed"])
        self.assertTrue(r2["allowed"])
        self.assertFalse(r3["allowed"])
        self.assertTrue(r3["tripped"])
        self.assertEqual(r3.get("breaker_type"), "semantic_non_convergence")

        conn = self.cb.manager.get_connection()
        try:
            ev = conn.execute(
                "SELECT breaker_type, action_taken FROM circuit_breaker_events WHERE session_id = ?;",
                ("sess-sem",),
            ).fetchone()
            self.assertIsNotNone(ev)
            self.assertEqual(ev["breaker_type"], "semantic_non_convergence")
            self.assertEqual(ev["action_taken"], "tripped")

            dl = conn.execute(
                "SELECT failure_code, details_json FROM dead_letter_spans WHERE session_id = ?;",
                ("sess-sem",),
            ).fetchone()
            self.assertIsNotNone(dl)
            self.assertEqual(dl["failure_code"], "semantic_non_convergence")
            details = json.loads(dl["details_json"])
            self.assertEqual(details.get("state_digest"), "digest-unchanged")
            self.assertIn("tool_sig", details)
            self.assertIn("similarity", details)
        finally:
            conn.close()

    def test_non_trip_when_state_changes_or_prompts_diverge(self):
        self.assertTrue(hasattr(self.cb, "evaluate_progress"), "evaluate_progress not implemented")
        p1 = "fix database timeout error inside the telemetry manager sqlite connection pool handler"
        p2 = "please fix database timeout error inside the telemetry manager sqlite connection pool handler"
        p3 = "please fix database timeout error inside the telemetry manager sqlite connection pool handler immediately"

        for idx, (prompt, digest) in enumerate(zip((p1, p2, p3), ("st-1", "st-2", "st-3")), start=1):
            res = self.cb.evaluate_progress("sess-progress", prompt, state_digest=digest, tool_sig=f"t:{idx}")
            self.assertTrue(res["allowed"])
            self.assertFalse(res["tripped"])

        divergent = [
            "inspect prefix cache sqlite schema migration script",
            "configure kubernetes readiness probe timeout settings",
            "summarize benchmark markdown matrix delta badges",
        ]
        for idx, prompt in enumerate(divergent, start=1):
            res = self.cb.evaluate_progress("sess-div", prompt, state_digest="st-same", tool_sig=f"d:{idx}")
            self.assertTrue(res["allowed"])
            self.assertFalse(res["tripped"])

    def test_backward_compatibility_record_and_evaluate(self):
        prompt = "Legacy API check for repetitive failure"
        r1 = self.cb.record_and_evaluate("sess-legacy", prompt, success=False)
        r2 = self.cb.record_and_evaluate("sess-legacy", prompt, success=False)
        r3 = self.cb.record_and_evaluate("sess-legacy", prompt, success=False)

        self.assertTrue(r1["allowed"])
        self.assertTrue(r2["allowed"])
        self.assertFalse(r3["allowed"])
        self.assertTrue(r3["tripped"])


if __name__ == "__main__":
    unittest.main()
