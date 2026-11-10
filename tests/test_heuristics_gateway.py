"""Unit tests for Zero-Token Heuristics Gateway (Slice 1.1)."""

import time
import unittest

from orchestrar.core.heuristics_gateway import (
    HeuristicMatchResult,
    HeuristicRule,
    MatchType,
    ZeroTokenGateway,
)


class TestZeroTokenGateway(unittest.TestCase):
    """Test suite verifying deterministic fast-path classification."""

    def setUp(self) -> None:
        self.gateway = ZeroTokenGateway()

    def test_exact_match_bypasses_llm(self) -> None:
        """Exact command matches must bypass LLM inference with 0 tokens."""
        cases = ["status", "doctor", "plans", "  status  "]
        for cmd in cases:
            res: HeuristicMatchResult = self.gateway.evaluate(cmd)
            self.assertTrue(res.bypass_llm, f"Failed bypass for {cmd}")
            self.assertEqual(res.tokens_used, 0)
            self.assertIsNotNone(res.action)

    def test_prefix_match_with_args(self) -> None:
        """Prefix commands should match and extract arguments cleanly."""
        res_diff = self.gateway.evaluate("git diff --staged")
        self.assertTrue(res_diff.bypass_llm)
        self.assertEqual(res_diff.tokens_used, 0)
        self.assertIn("flags", res_diff.args)
        self.assertEqual(res_diff.args["flags"], "--staged")

        res_test = self.gateway.evaluate("test unit/test_core.py")
        self.assertTrue(res_test.bypass_llm)
        self.assertEqual(res_test.args.get("target"), "unit/test_core.py")

    def test_latency_budget_under_5ms(self) -> None:
        """Evaluation must strictly complete in under 5.0ms."""
        start = time.perf_counter()
        res = self.gateway.evaluate("status")
        elapsed_ms = (time.perf_counter() - start) * 1000.0

        self.assertLess(elapsed_ms, 5.0, f"Gateway took {elapsed_ms:.3f}ms")
        self.assertLess(res.latency_actual_ms, 5.0)
        self.assertEqual(res.tokens_used, 0)

    def test_generative_prompt_escalates_to_l0(self) -> None:
        """Complex generative prompts must escalate to L0 with bypass_llm=False."""
        prompts = [
            "please refactor heuristics gateway to be faster",
            "how can I configure distributed tracing with phoenix?",
            "write a test case for user authentication",
        ]
        for prompt in prompts:
            res = self.gateway.evaluate(prompt)
            self.assertFalse(res.bypass_llm, f"Should escalate prompt: {prompt}")
            self.assertIsNone(res.action)
            self.assertEqual(res.tokens_used, 0)

    def test_boundary_prevents_false_positive(self) -> None:
        """Exact commands within natural sentences must not trigger false positive."""
        prompt = "status of the deployment is broken please fix"
        res = self.gateway.evaluate(prompt)
        self.assertFalse(res.bypass_llm, "Natural query containing 'status' matched")
        self.assertIsNone(res.action)


if __name__ == "__main__":
    unittest.main()
