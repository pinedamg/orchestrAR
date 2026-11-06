"""Console log entry data model."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Optional


@dataclass
class ConsoleEntry:
    level: str  # 'error' | 'warn' | 'info' | 'log'
    text: str
    timestamp: str
    source: Optional[str] = None
    line: Optional[int] = None
