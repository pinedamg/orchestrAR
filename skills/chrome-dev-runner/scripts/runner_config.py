"""Runner configuration data model."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Optional


@dataclass
class RunnerConfig:
    url: str
    preset: Optional[str] = None
    port: int = 9222
    profile: str = "default"
    profile_dir: Optional[str] = None
    headless: bool = False
    allow_prod: bool = False
    devtools: bool = True
    custom_flags: list[str] = field(default_factory=list)
