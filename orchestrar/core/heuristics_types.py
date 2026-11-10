"""Data models and enums for zero-token heuristics gateway."""

from dataclasses import dataclass
from enum import Enum
from typing import Any


class MatchType(str, Enum):
    """Supported match strategies for deterministic heuristics."""

    EXACT = "exact"
    PREFIX = "prefix"
    REGEX = "regex"


@dataclass(frozen=True)
class HeuristicRule:
    """Immutable rule for zero-token heuristic dispatch."""

    pattern: str
    match_type: MatchType
    action: str
    handler: Any = None
    arg_key: str | None = None
    latency_budget_ms: float = 5.0
