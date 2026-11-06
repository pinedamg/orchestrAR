"""CDP command data model."""

from __future__ import annotations

import json
from dataclasses import dataclass, field
from typing import Any


@dataclass
class CDPCommand:
    id: int
    method: str
    params: dict[str, Any] = field(default_factory=dict)

    def to_json(self) -> str:
        payload: dict[str, Any] = {"id": self.id, "method": self.method}
        if self.params:
            payload["params"] = self.params
        return json.dumps(payload)
