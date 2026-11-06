"""CDP response data model."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any, Optional


@dataclass
class CDPResponse:
    id: int
    result: Optional[dict[str, Any]] = None
    error: Optional[dict[str, Any]] = None
