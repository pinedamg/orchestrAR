"""Zero-Token Heuristics Gateway for deterministic fast-path evaluation."""

import logging
import re
import time
from typing import Any

from orchestrar.core.heuristics_result import HeuristicMatchResult
from orchestrar.core.heuristics_types import HeuristicRule, MatchType

__all__ = [
    "HeuristicMatchResult",
    "HeuristicRule",
    "MatchType",
    "ZeroTokenGateway",
]

_LOGGER = logging.getLogger(__name__)

ACTION_SHOW_STATUS = "show_status"
ACTION_RUN_DOCTOR = "run_doctor"
ACTION_LIST_PLANS = "list_plans"
ACTION_GIT_DIFF = "git_diff"
ACTION_RUN_TEST = "run_test"

KEY_FLAGS = "flags"
KEY_TARGET = "target"

DEFAULT_RULES: tuple[HeuristicRule, ...] = (
    HeuristicRule(
        pattern="status", match_type=MatchType.EXACT, action=ACTION_SHOW_STATUS
    ),
    HeuristicRule(
        pattern="doctor", match_type=MatchType.EXACT, action=ACTION_RUN_DOCTOR
    ),
    HeuristicRule(
        pattern="plans", match_type=MatchType.EXACT, action=ACTION_LIST_PLANS
    ),
    HeuristicRule(
        pattern="git diff",
        match_type=MatchType.PREFIX,
        action=ACTION_GIT_DIFF,
        arg_key=KEY_FLAGS,
    ),
    HeuristicRule(
        pattern="test",
        match_type=MatchType.PREFIX,
        action=ACTION_RUN_TEST,
        arg_key=KEY_TARGET,
    ),
)


class ZeroTokenGateway:
    """Deterministic fast-path evaluator that short-circuits LLM calls."""

    def __init__(self, rules: list[HeuristicRule] | None = None) -> None:
        self._rules: list[HeuristicRule] = (
            list(rules) if rules is not None else list(DEFAULT_RULES)
        )

    def evaluate(self, prompt: str) -> HeuristicMatchResult:
        """Evaluate input prompt against heuristic rules with sub-5ms latency."""
        start_time = time.perf_counter()
        cleaned = prompt.strip()
        if not cleaned:
            return self._build_miss(start_time)

        for rule in self._rules:
            matched, args = self._match_rule(rule, cleaned)
            if matched:
                return self._build_hit(rule, args, start_time)

        return self._build_miss(start_time)

    def _match_rule(
        self, rule: HeuristicRule, text: str
    ) -> tuple[bool, dict[str, Any]]:
        """Dispatch evaluation to appropriate matcher strategy."""
        if rule.match_type is MatchType.EXACT:
            return self._match_exact(rule, text)
        if rule.match_type is MatchType.PREFIX:
            return self._match_prefix(rule, text)
        if rule.match_type is MatchType.REGEX:
            return self._match_regex(rule, text)
        return False, {}

    def _match_exact(
        self, rule: HeuristicRule, text: str
    ) -> tuple[bool, dict[str, Any]]:
        """Exact match comparator requiring identical normalized string."""
        if text.lower() == rule.pattern.lower():
            return True, {}
        return False, {}

    def _match_prefix(
        self, rule: HeuristicRule, text: str
    ) -> tuple[bool, dict[str, Any]]:
        """Prefix match extractor checking boundary spacing and capturing arguments."""
        lowered = text.lower()
        pat_lower = rule.pattern.lower()
        if lowered == pat_lower:
            args = {rule.arg_key: ""} if rule.arg_key else {}
            return True, args
        prefix_boundary = f"{pat_lower} "
        if lowered.startswith(prefix_boundary):
            remainder = text[len(rule.pattern) :].strip()
            args = {rule.arg_key: remainder} if rule.arg_key else {}
            return True, args
        return False, {}

    def _match_regex(
        self, rule: HeuristicRule, text: str
    ) -> tuple[bool, dict[str, Any]]:
        """Regular expression matcher capturing named groups as arguments."""
        match = re.search(rule.pattern, text)
        if match:
            return True, match.groupdict()
        return False, {}

    def _build_hit(
        self, rule: HeuristicRule, args: dict[str, Any], start_time: float
    ) -> HeuristicMatchResult:
        """Construct positive match result with computed execution latency."""
        elapsed_ms = (time.perf_counter() - start_time) * 1000.0
        return HeuristicMatchResult(
            bypass_llm=True,
            action=rule.action,
            handler=rule.handler,
            args=args,
            latency_budget_ms=rule.latency_budget_ms,
            latency_actual_ms=elapsed_ms,
            tokens_used=0,
        )

    def _build_miss(self, start_time: float) -> HeuristicMatchResult:
        """Construct escalation fallback result when no heuristic triggers."""
        elapsed_ms = (time.perf_counter() - start_time) * 1000.0
        return HeuristicMatchResult(
            bypass_llm=False,
            action=None,
            handler=None,
            args={},
            latency_budget_ms=5.0,
            latency_actual_ms=elapsed_ms,
            tokens_used=0,
        )
