"""Preset definitions and loader for Chrome Dev Runner."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Optional, Union

try:
    from .device_preset import DevicePreset
except ImportError:
    from device_preset import DevicePreset  # type: ignore

OFFICIAL_PRESETS: dict[str, DevicePreset] = {
    "samsung-a55": DevicePreset(
        name="samsung-a55",
        width=384,
        height=854,
        device_scale_factor=2.8125,
        user_agent=(
            "Mozilla/5.0 (Linux; Android 14; SM-A556B) AppleWebKit/537.36 "
            "(KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36"
        ),
        touch=True,
        mobile=True,
    ),
    "iphone-15": DevicePreset(
        name="iphone-15",
        width=393,
        height=852,
        device_scale_factor=3.0,
        user_agent=(
            "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) "
            "WebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
        ),
        touch=True,
        mobile=True,
    ),
    "desktop-1080p": DevicePreset(
        name="desktop-1080p",
        width=1920,
        height=1080,
        device_scale_factor=1.0,
        user_agent=(
            "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 "
            "(KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"
        ),
        touch=False,
        mobile=False,
    ),
    "responsive": DevicePreset(
        name="responsive",
        width=1280,
        height=800,
        device_scale_factor=1.0,
        user_agent="",
        touch=False,
        mobile=False,
    ),
}

DEFAULT_PRESETS_PATH = Path(__file__).resolve().parent.parent / "presets.json"


def load_presets(
    custom_presets_path: Optional[Union[str, Path]] = None,
    path: Optional[Union[str, Path]] = None,
) -> dict[str, DevicePreset]:
    """Load presets from presets.json or custom file, falling back to OFFICIAL_PRESETS."""
    target = path if path is not None else custom_presets_path
    file_path = Path(target) if target is not None else DEFAULT_PRESETS_PATH

    presets: dict[str, DevicePreset] = dict(OFFICIAL_PRESETS)
    if not file_path.is_file():
        return presets

    try:
        with open(file_path, "r", encoding="utf-8") as f:
            data = json.load(f)
        if isinstance(data, dict):
            for name, preset_dict in data.items():
                if isinstance(preset_dict, dict):
                    preset_data = dict(preset_dict)
                    preset_data.setdefault("name", name)
                    presets[name] = DevicePreset(**preset_data)
    except Exception:
        return dict(OFFICIAL_PRESETS)

    return presets
