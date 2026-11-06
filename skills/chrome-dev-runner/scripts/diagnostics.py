"""Diagnostic service, CDP event handling, screenshot capture, and verdict calculation."""

from __future__ import annotations

import base64
import datetime
import json
import logging
from pathlib import Path
import time
from typing import Any, Optional

try:
    from .config import CDPResponse, TargetInfo
    from .console_entry import ConsoleEntry
    from .diagnostic_report import DiagnosticReport
    from .network_failure_entry import NetworkFailureEntry
except ImportError:
    from config import CDPResponse, TargetInfo  # type: ignore
    from console_entry import ConsoleEntry  # type: ignore
    from diagnostic_report import DiagnosticReport  # type: ignore
    from network_failure_entry import NetworkFailureEntry  # type: ignore

logger = logging.getLogger("chrome_dev_runner.diagnostics")

__all__ = ["DiagnosticService", "compute_verdict", "run_diagnostics"]


def _format_timestamp(ts: Any) -> str:
    """Format numeric or string timestamp into standard ISO string."""
    if isinstance(ts, (int, float)):
        secs = ts / 1000.0 if ts > 1e11 else float(ts)
        try:
            return datetime.datetime.fromtimestamp(secs, tz=datetime.timezone.utc).isoformat()
        except Exception:
            return datetime.datetime.now(datetime.timezone.utc).isoformat()
    return ts if isinstance(ts, str) and ts else datetime.datetime.now(datetime.timezone.utc).isoformat()


def compute_verdict(
    console_entries: list[ConsoleEntry],
    network_failures: list[NetworkFailureEntry],
    has_unhandled_exception: bool = False,
) -> str:
    """Compute overall status verdict from diagnostic results."""
    if has_unhandled_exception:
        return "ERROR"
    if any(e.level.lower() == "error" for e in console_entries) or len(network_failures) > 0:
        return "FAIL"
    if any(e.level.lower() in ("warn", "warning") for e in console_entries):
        return "WARN"
    return "PASS"


class DiagnosticService:
    """Service to collect console/network events, capture screenshots, and assess health."""

    def __init__(self) -> None:
        self.console_entries: list[ConsoleEntry] = []
        self.network_failures: list[NetworkFailureEntry] = []
        self.has_unhandled_exceptions: bool = False
        self._pending_requests: dict[str, dict[str, Any]] = {}
        self._subscribed_clients: set[int] = set()

    def subscribe_events(self, cdp_client: Any) -> None:
        """Register listeners for CDP diagnostic events."""
        client_id = id(cdp_client)
        if client_id in self._subscribed_clients:
            return
        self._subscribed_clients.add(client_id)

        cdp_client.on_event("Runtime.consoleAPICalled", self._handle_console_api_called)
        cdp_client.on_event("Runtime.exceptionThrown", self._handle_exception_thrown)
        cdp_client.on_event("Network.requestWillBeSent", self._handle_request_will_be_sent)
        cdp_client.on_event("Network.loadingFailed", self._handle_loading_failed)
        cdp_client.on_event("Network.responseReceived", self._handle_response_received)

    def _handle_console_api_called(self, params: dict[str, Any]) -> None:
        parts = [
            str(a.get("value", a.get("description", json.dumps(a))))
            if isinstance(a, dict) else str(a)
            for a in params.get("args", [])
        ]
        text = " ".join(parts) if parts else str(params.get("text", ""))
        stack = params.get("stackTrace") or {}
        frames = stack.get("callFrames", []) if isinstance(stack, dict) else []
        source = frames[0].get("url") if frames and isinstance(frames[0], dict) else None
        line = frames[0].get("lineNumber") if frames and isinstance(frames[0], dict) else None
        self.console_entries.append(
            ConsoleEntry(
                level=str(params.get("type", "log")),
                text=text,
                timestamp=_format_timestamp(params.get("timestamp")),
                source=source,
                line=line,
            )
        )

    def _handle_exception_thrown(self, params: dict[str, Any]) -> None:
        self.has_unhandled_exceptions = True
        details = params.get("exceptionDetails", {})
        text = details.get("text", "")
        exc_obj = details.get("exception") or {}
        desc = exc_obj.get("description") if isinstance(exc_obj, dict) else None
        if desc and desc not in text:
            text = f"{text}: {desc}" if text else str(desc)

        source = details.get("url")
        line = details.get("lineNumber")
        if not source or line is None:
            frames = (details.get("stackTrace") or {}).get("callFrames", [])
            if frames and isinstance(frames[0], dict):
                source = source or frames[0].get("url")
                line = line if line is not None else frames[0].get("lineNumber")

        self.console_entries.append(
            ConsoleEntry(
                level="error",
                text=text or "Unhandled exception",
                timestamp=_format_timestamp(params.get("timestamp")),
                source=source,
                line=line,
            )
        )

    def _handle_request_will_be_sent(self, params: dict[str, Any]) -> None:
        req_id = params.get("requestId")
        if req_id is not None:
            self._pending_requests[str(req_id)] = params.get("request", {})

    def _handle_loading_failed(self, params: dict[str, Any]) -> None:
        req = self._pending_requests.get(str(params.get("requestId", "")), {})
        self.network_failures.append(
            NetworkFailureEntry(
                url=req.get("url") or str(params.get("url", "")),
                method=req.get("method", "GET"),
                error_text=str(params.get("errorText", "Network loading failed")),
                timestamp=_format_timestamp(params.get("timestamp")),
                status_code=None,
            )
        )

    def _handle_response_received(self, params: dict[str, Any]) -> None:
        resp = params.get("response") or {}
        code = resp.get("status")
        if isinstance(code, int) and code >= 400:
            req = self._pending_requests.get(str(params.get("requestId", "")), {})
            status_text = resp.get("statusText", "")
            self.network_failures.append(
                NetworkFailureEntry(
                    url=resp.get("url") or req.get("url", ""),
                    method=req.get("method", "GET"),
                    error_text=f"HTTP {code} {status_text}".strip(),
                    timestamp=_format_timestamp(params.get("timestamp")),
                    status_code=code,
                )
            )

    def capture_screenshot(self, cdp_client: Any, screenshot_path: str, format: str = "png") -> str:
        """Capture screenshot via CDP and write decoded bytes to disk."""
        resp = cdp_client.send_command("Page.captureScreenshot", {"format": format})
        error = resp.get("error") if isinstance(resp, dict) else getattr(resp, "error", None)
        if error:
            msg = error.get("message", "Screenshot failed") if isinstance(error, dict) else str(error)
            raise RuntimeError(f"Screenshot failed: {msg}")

        result = resp.get("result") if isinstance(resp, dict) else getattr(resp, "result", None)
        b64_data = (result or {}).get("data")
        if not b64_data:
            raise RuntimeError("Screenshot returned empty or missing data")

        out_path = Path(screenshot_path)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        raw = base64.b64decode(b64_data)
        out_path.write_bytes(raw)
        logger.info(json.dumps({"event": "screenshot_captured", "path": str(out_path), "size_bytes": len(raw)}))
        return str(out_path)

    def compute_verdict(
        self,
        console_entries: Optional[list[ConsoleEntry]] = None,
        network_failures: Optional[list[NetworkFailureEntry]] = None,
        has_unhandled_exception: Optional[bool] = None,
    ) -> str:
        """Compute diagnostic verdict based on internal state or passed parameters."""
        entries = self.console_entries if console_entries is None else console_entries
        failures = self.network_failures if network_failures is None else network_failures
        unhandled = self.has_unhandled_exceptions if has_unhandled_exception is None else has_unhandled_exception
        return compute_verdict(entries, failures, has_unhandled_exception=unhandled)

    def run_diagnostics(
        self,
        cdp_client: Any,
        url: str,
        screenshot_path: Optional[str] = None,
        timeout: float = 2.0,
    ) -> DiagnosticReport:
        """Run complete diagnostic pass on target URL with event capturing."""
        logger.info(json.dumps({"event": "run_diagnostics_started", "url": url, "timeout": timeout}))
        self.subscribe_events(cdp_client)

        for domain in ("Runtime.enable", "Network.enable", "Page.enable"):
            cdp_client.send_command(domain)
        cdp_client.send_command("Page.navigate", {"url": url})

        if timeout > 0:
            time.sleep(timeout)

        saved = self.capture_screenshot(cdp_client, screenshot_path) if screenshot_path else None
        verdict = self.compute_verdict(self.console_entries, self.network_failures, self.has_unhandled_exceptions)
        report = DiagnosticReport(
            url=url,
            timestamp=datetime.datetime.now(datetime.timezone.utc).isoformat(),
            status=verdict,
            console_errors=list(self.console_entries),
            network_failures=list(self.network_failures),
            screenshot_path=saved,
            target_info=getattr(cdp_client, "target", None),
            raw_verdict=verdict,
        )
        logger.info(json.dumps({"event": "run_diagnostics_finished", "url": url, "status": verdict}))
        return report


def run_diagnostics(
    cdp_client: Any,
    url: str,
    screenshot_path: Optional[str] = None,
    timeout: float = 2.0,
) -> DiagnosticReport:
    """Helper function to run diagnostics with a fresh DiagnosticService instance."""
    service = DiagnosticService()
    return service.run_diagnostics(cdp_client, url=url, screenshot_path=screenshot_path, timeout=timeout)
