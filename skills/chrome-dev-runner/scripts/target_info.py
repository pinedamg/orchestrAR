"""Target info data model."""

from __future__ import annotations

from dataclasses import dataclass


@dataclass
class TargetInfo:
    target_id: str
    title: str
    url: str
    browser_version: str = ""
    websocket_debugger_url: str = ""
