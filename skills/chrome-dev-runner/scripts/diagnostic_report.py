"""Diagnostic report data model."""

from __future__ import annotations

from dataclasses import asdict, dataclass, field
from typing import Any, Optional

try:
    from .console_entry import ConsoleEntry
    from .network_failure_entry import NetworkFailureEntry
    from .target_info import TargetInfo
except ImportError:
    from console_entry import ConsoleEntry  # type: ignore
    from network_failure_entry import NetworkFailureEntry  # type: ignore
    from target_info import TargetInfo  # type: ignore


@dataclass
class DiagnosticReport:
    url: str
    timestamp: str
    status: str  # 'PASS' | 'WARN' | 'FAIL' | 'ERROR'
    console_errors: list[ConsoleEntry] = field(default_factory=list)
    network_failures: list[NetworkFailureEntry] = field(default_factory=list)
    screenshot_path: Optional[str] = None
    target_info: Optional[TargetInfo] = None
    raw_verdict: str = ""

    def to_dict(self) -> dict[str, Any]:
        return asdict(self)
