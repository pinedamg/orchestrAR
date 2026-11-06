"""Universal Chrome Dev Runner configuration models and presets.

Implements data models, CDP schemas, and preset loader using Python 3 stdlib.
"""

from __future__ import annotations

from typing import Literal

try:
    from .cdp_command import CDPCommand
    from .cdp_response import CDPResponse
    from .console_entry import ConsoleEntry
    from .device_preset import DevicePreset
    from .diagnostic_report import DiagnosticReport
    from .network_failure_entry import NetworkFailureEntry
    from .preset_loader import DEFAULT_PRESETS_PATH, OFFICIAL_PRESETS, load_presets
    from .runner_config import RunnerConfig
    from .target_info import TargetInfo
except ImportError:
    from cdp_command import CDPCommand  # type: ignore
    from cdp_response import CDPResponse  # type: ignore
    from console_entry import ConsoleEntry  # type: ignore
    from device_preset import DevicePreset  # type: ignore
    from diagnostic_report import DiagnosticReport  # type: ignore
    from network_failure_entry import NetworkFailureEntry  # type: ignore
    from preset_loader import (  # type: ignore
        DEFAULT_PRESETS_PATH,
        OFFICIAL_PRESETS,
        load_presets,
    )
    from runner_config import RunnerConfig  # type: ignore
    from target_info import TargetInfo  # type: ignore

DiagnosticStatus = Literal["PASS", "WARN", "FAIL", "ERROR"]
LogLevel = Literal["error", "warn", "info", "log"]

__all__ = [
    "CDPCommand",
    "CDPResponse",
    "ConsoleEntry",
    "DEFAULT_PRESETS_PATH",
    "DevicePreset",
    "DiagnosticReport",
    "DiagnosticStatus",
    "LogLevel",
    "NetworkFailureEntry",
    "OFFICIAL_PRESETS",
    "RunnerConfig",
    "TargetInfo",
    "load_presets",
]
