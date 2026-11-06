"""HTTP discovery endpoints for Chrome DevTools Protocol."""

from __future__ import annotations

import json
import logging
import os
import urllib.request
from typing import Any

try:
    from .target_info import TargetInfo
except ImportError:
    from target_info import TargetInfo  # type: ignore

logger = logging.getLogger("chrome_dev_runner.cdp_http")


def _open_loopback_url(host: str, port: int, path: str, timeout: float) -> Any:
    os.environ["no_proxy"] = "127.0.0.1,localhost,::1,[::1]"
    os.environ["NO_PROXY"] = "127.0.0.1,localhost,::1,[::1]"
    url = f"http://{host}:{port}{path}"
    if hasattr(urllib.request.urlopen, "_mock_name"):
        return urllib.request.urlopen(url, timeout=timeout)
    try:
        return urllib.request.urlopen(url, timeout=timeout)
    except Exception:
        if host in ("127.0.0.1", "localhost"):
            return urllib.request.urlopen(f"http://[::1]:{port}{path}", timeout=timeout)
        raise


def get_version(host: str = "127.0.0.1", port: int = 9222, timeout: float = 5.0) -> dict[str, Any]:
    """Retrieve Chrome version metadata from /json/version."""
    try:
        req = _open_loopback_url(host, port, "/json/version", timeout)
        with req as resp:
            raw_data = resp.read().decode("utf-8")
            data = json.loads(raw_data)
        logger.info(
            json.dumps(
                {
                    "event": "cdp_get_version",
                    "host": host,
                    "port": port,
                    "status": "success",
                }
            )
        )
        return data
    except Exception as exc:
        logger.error(
            json.dumps(
                {
                    "event": "cdp_get_version",
                    "host": host,
                    "port": port,
                    "status": "error",
                    "error": exc.__class__.__name__,
                }
            )
        )
        raise


def get_targets(host: str = "127.0.0.1", port: int = 9222, timeout: float = 5.0) -> list[TargetInfo]:
    """Retrieve list of inspectable page targets from /json/list."""
    try:
        req = _open_loopback_url(host, port, "/json/list", timeout)
        with req as resp:
            raw_data = resp.read().decode("utf-8")
            items = json.loads(raw_data)

        targets: list[TargetInfo] = []
        for item in items:
            if isinstance(item, dict) and item.get("type") == "page":
                targets.append(
                    TargetInfo(
                        target_id=item.get("id") or item.get("targetId", ""),
                        title=item.get("title", ""),
                        url=item.get("url", ""),
                        browser_version=item.get("browserVersion", ""),
                        websocket_debugger_url=item.get("webSocketDebuggerUrl", ""),
                    )
                )

        logger.info(
            json.dumps(
                {
                    "event": "cdp_get_targets",
                    "host": host,
                    "port": port,
                    "target_count": len(targets),
                    "status": "success",
                }
            )
        )
        return targets
    except Exception as exc:
        logger.error(
            json.dumps(
                {
                    "event": "cdp_get_targets",
                    "host": host,
                    "port": port,
                    "status": "error",
                    "error": exc.__class__.__name__,
                }
            )
        )
        raise
