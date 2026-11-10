"""Match result model for zero-token heuristics gateway."""

from dataclasses import dataclass, field
from typing import Any


@dataclass
class HeuristicMatchResult:
    """Outcome of evaluating prompt against zero-token fast-path rules."""

    bypass_llm: bool
    action: str | None = None
    handler: Any = None
    args: dict[str, Any] = field(default_factory=dict)
    latency_budget_ms: float = 5.0
    latency_actual_ms: float = 0.0
    tokens_used: int = 0
