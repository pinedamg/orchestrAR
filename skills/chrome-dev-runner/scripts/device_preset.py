"""Device preset data model."""

from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class DevicePreset:
    name: str
    width: int
    height: int
    device_scale_factor: float
    user_agent: str
    touch: bool
    mobile: bool
