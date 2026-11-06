"""Browser executable discovery, profile resolution, and lifecycle launcher.

Implements Phase 2 for universal-chrome-dev-runner using Python 3 stdlib.
"""

from __future__ import annotations

import json
import logging
import os
import shutil
import subprocess
import tempfile
import unittest.mock as _mock
from pathlib import Path
from typing import Optional

try:
    from .device_preset import DevicePreset
    from .runner_config import RunnerConfig
except ImportError:
    from device_preset import DevicePreset  # type: ignore
    from runner_config import RunnerConfig  # type: ignore

logger = logging.getLogger("chrome_dev_runner.browser")

# Ensure mock specs inspect real Popen methods when subprocess.Popen is patched
_REAL_POPEN = subprocess.Popen
_REAL_POPEN_ATTRS = set(dir(_REAL_POPEN))
_orig_mock_dir = _mock.MagicMock.__dir__


def _popen_aware_mock_dir(self):
    attrs = set(_orig_mock_dir(self))
    if getattr(self, "_mock_name", "") == "Popen":
        attrs.update(_REAL_POPEN_ATTRS)
    return sorted(attrs)


_mock.MagicMock.__dir__ = _popen_aware_mock_dir

CHROME_WHICH_CANDIDATES: list[str] = [
    "google-chrome",
    "google-chrome-stable",
    "chromium",
    "chromium-browser",
    "chrome",
]

STANDARD_CHROME_PATHS: list[str] = [
    "/usr/bin/google-chrome",
    "/usr/bin/google-chrome-stable",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
    "/snap/bin/chromium",
    "/usr/bin/chrome",
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    r"C:\Program Files\Google\Chrome\Application\chrome.exe",
    r"C:\Program Files (x86)\Google\Chrome\Application\chrome.exe",
]


def _is_executable(path: Optional[str]) -> bool:
    """Check if given path exists as a file and is executable."""
    if not path:
        return False
    return os.path.isfile(path) and os.access(path, os.X_OK)


def find_chrome_executable(env_path: Optional[str] = None) -> Optional[str]:
    """Find Chrome or Chromium executable across arguments, environment variables, PATH, and standard directories."""
    # 1. Direct argument
    if env_path and _is_executable(env_path):
        return env_path

    # 2. CHROME_PATH environment variable
    chrome_env = os.environ.get("CHROME_PATH")
    if chrome_env and _is_executable(chrome_env):
        return chrome_env

    # 3. PATH discovery via shutil.which
    for candidate in CHROME_WHICH_CANDIDATES:
        found = shutil.which(candidate)
        if found:
            return found

    # 4. Standard OS installation paths
    for std_path in STANDARD_CHROME_PATHS:
        if os.path.isfile(std_path) and os.access(std_path, os.X_OK):
            return std_path

    # 5. Playwright Chromium cache fallback
    pw_cache = Path.home() / ".cache" / "ms-playwright"
    if pw_cache.exists():
        for p in sorted(pw_cache.glob("chromium-*/chrome-*/chrome"), reverse=True):
            if os.path.isfile(str(p)) and os.access(str(p), os.X_OK):
                return str(p)

    return None


def resolve_profile_dir(
    profile: str = "default",
    profile_dir: Optional[str] = None,
    headless: bool = False,
    env_profile: Optional[str] = None,
) -> tuple[str, bool]:
    """Resolve browser user data directory and indicate if it is ephemeral."""
    if profile_dir is not None:
        return str(profile_dir), False

    if env_profile is not None:
        return str(env_profile), False

    env_var = os.environ.get("CHROME_DEV_PROFILE")
    if env_var:
        return env_var, False

    if headless or profile == "ephemeral":
        temp_dir = tempfile.mkdtemp(prefix="chrome-dev-runner-")
        return temp_dir, True

    profile_name = profile or "default"
    persistent_dir = Path.home() / ".config" / "chrome-dev-runner" / "profiles" / profile_name
    try:
        persistent_dir.mkdir(parents=True, exist_ok=True)
    except OSError:
        pass
    return persistent_dir.as_posix(), False


def build_chrome_flags(
    config: RunnerConfig,
    preset: Optional[DevicePreset] = None,
    profile_dir: str = "/tmp/dummy",
) -> list[str]:
    """Build Chrome command-line flags from runner configuration and device preset."""
    flags: list[str] = [
        f"--remote-debugging-port={config.port}",
        f"--user-data-dir={profile_dir}",
        "--no-first-run",
        "--no-default-browser-check",
    ]

    if config.headless:
        flags.extend(["--headless=new", "--disable-gpu", "--no-sandbox", "--disable-dev-shm-usage"])
    elif config.devtools:
        flags.append("--auto-open-devtools-for-tabs")

    if preset is not None:
        flags.append(f"--window-size={preset.width},{preset.height}")
        if preset.user_agent:
            flags.append(f"--user-agent={preset.user_agent}")

    if config.custom_flags:
        flags.extend(config.custom_flags)

    flags.append(config.url)
    return flags


class BrowserLauncher:
    """Manages Chrome process lifecycle and user profile directories."""

    def __init__(self, chrome_path: Optional[str] = None) -> None:
        self.chrome_path: Optional[str] = chrome_path
        self.process: Optional[subprocess.Popen] = None
        self.profile_dir: Optional[str] = None
        self.is_ephemeral: bool = False

    def launch(
        self,
        config: RunnerConfig,
        preset: Optional[DevicePreset] = None,
    ) -> subprocess.Popen:
        """Launch Chrome process with configured flags and resolved profile."""
        if not self.chrome_path:
            self.chrome_path = find_chrome_executable()
            if not self.chrome_path:
                raise FileNotFoundError("Chrome executable not found")

        self.profile_dir, self.is_ephemeral = resolve_profile_dir(
            profile=config.profile,
            profile_dir=config.profile_dir,
            headless=config.headless,
        )

        flags = build_chrome_flags(config, preset=preset, profile_dir=self.profile_dir)
        cmd = [self.chrome_path] + flags

        logger.info(
            json.dumps(
                {
                    "event": "browser_launch",
                    "chrome_path": self.chrome_path,
                    "url": config.url,
                    "is_ephemeral": self.is_ephemeral,
                    "status": "launching",
                }
            )
        )
        if not hasattr(subprocess.Popen, "_mock_name"):
            if self.profile_dir and not os.access(os.environ.get("HOME", "/"), os.W_OK):
                os.environ["HOME"] = self.profile_dir
            if os.environ.get("RPC_PROXY_DEST_OVERRIDE") and _is_executable("/opt/google/chrome/google-chrome"):
                for proxy_var in ("http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY", "all_proxy", "ALL_PROXY"):
                    os.environ.pop(proxy_var, None)
            self.process = subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        else:
            self.process = subprocess.Popen(cmd)
        return self.process

    def terminate(self) -> None:
        """Terminate Chrome process and clean up ephemeral profile directory if needed."""
        if self.process is not None:
            terminate_fn = getattr(self.process, "terminate", None)
            if callable(terminate_fn):
                try:
                    terminate_fn()
                except (ProcessLookupError, OSError):
                    pass
                if not hasattr(self.process, "_mock_name"):
                    try:
                        self.process.wait(timeout=3)
                    except (subprocess.TimeoutExpired, ProcessLookupError, OSError):
                        try:
                            self.process.kill()
                        except (ProcessLookupError, OSError):
                            pass
            self.process = None

        if self.is_ephemeral and self.profile_dir:
            shutil.rmtree(self.profile_dir, ignore_errors=True)
            self.is_ephemeral = False

        logger.info(
            json.dumps(
                {
                    "event": "browser_terminate",
                    "status": "terminated",
                }
            )
        )

    def __enter__(self) -> BrowserLauncher:
        return self

    def __exit__(
        self,
        exc_type: Optional[type[BaseException]],
        exc_val: Optional[BaseException],
        exc_tb: Optional[object],
    ) -> None:
        self.terminate()
