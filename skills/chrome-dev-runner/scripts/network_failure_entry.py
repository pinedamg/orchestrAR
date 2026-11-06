"""Network failure entry data model."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Optional


@dataclass
class NetworkFailureEntry:
    url: str
    method: str
    error_text: str
    timestamp: str
    status_code: Optional[int] = None
