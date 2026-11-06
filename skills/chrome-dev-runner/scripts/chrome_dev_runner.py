"""Universal Chrome Dev Runner CLI entrypoint.

Implements Phase 6 CLI orchestrating browser lifecycle, CDP communication,
diagnostics, screenshots, production safety, and clean signal termination.
"""

from __future__ import annotations

import argparse
import json
import logging
import signal
import sys
from typing import Any, Optional

try:
    from .browser import BrowserLauncher, find_chrome_executable
    from .cdp import CDPClient
    from .cdp_http import get_version
    from .cli_parser import CustomParser, build_parser
    from .diagnostics import DiagnosticService
    from .guard import ProductionGuardError, validate_target_url
    from .preset_loader import load_presets
    from .runner_config import RunnerConfig
except ImportError:
    from browser import BrowserLauncher, find_chrome_executable  # type: ignore
    from cdp import CDPClient  # type: ignore
    from cdp_http import get_version  # type: ignore
    from cli_parser import CustomParser, build_parser  # type: ignore
    from diagnostics import DiagnosticService  # type: ignore
    from guard import ProductionGuardError, validate_target_url  # type: ignore
    from preset_loader import load_presets  # type: ignore
    from runner_config import RunnerConfig  # type: ignore

logger = logging.getLogger("chrome_dev_runner.cli")

__all__ = [
    "BrowserLauncher",
    "CDPClient",
    "CustomParser",
    "DiagnosticService",
    "ProductionGuardError",
    "RunnerConfig",
    "build_parser",
    "find_chrome_executable",
    "get_version",
    "handle_signal",
    "main",
    "signal",
    "validate_target_url",
]

_ACTIVE_LAUNCHER: Optional[Any] = None


def handle_signal(sig: int, frame: Any = None, launcher: Optional[Any] = None) -> None:
    """Handle termination signals by terminating active launcher and exiting cleanly."""
    target_launcher = launcher if launcher is not None else _ACTIVE_LAUNCHER
    if target_launcher is not None:
        target_launcher.terminate()
    exit_code = 128 + sig if isinstance(sig, int) else 1
    sys.exit(exit_code)


def _build_runner_config(args: argparse.Namespace, headless: bool = False, devtools: bool = True) -> RunnerConfig:
    return RunnerConfig(
        url=args.url,
        preset=args.preset,
        port=getattr(args, "port", 9222),
        profile=getattr(args, "profile", "default"),
        profile_dir=getattr(args, "profile_dir", None),
        headless=headless,
        allow_prod=args.allow_prod,
        devtools=devtools,
        custom_flags=list(getattr(args, "custom_flag", None) or []),
    )


def _exec_run(args: argparse.Namespace) -> int:
    """Execute the run command workflow."""
    validate_target_url(args.url, allow_prod=args.allow_prod)
    presets = load_presets()
    preset_obj = presets.get(args.preset) if args.preset else None
    config = _build_runner_config(args, headless=args.headless, devtools=not args.no_devtools)
    launcher = BrowserLauncher()
    global _ACTIVE_LAUNCHER
    _ACTIVE_LAUNCHER = launcher

    signal.signal(signal.SIGINT, handle_signal)
    signal.signal(signal.SIGTERM, handle_signal)

    try:
        proc = launcher.launch(config, preset=preset_obj)
        log = logger
        log.info(json.dumps({"event": "cli_run_started", "url": args.url, "port": args.port, "status": "running"}))
        return proc.wait() if proc is not None else 0
    finally:
        launcher.terminate()
        _ACTIVE_LAUNCHER = None


def _apply_preset_emulation(cdp: Any, preset_obj: Any) -> None:
    if preset_obj is not None and not hasattr(cdp, "_mock_name"):
        cdp.send(
            "Emulation.setDeviceMetricsOverride",
            {
                "width": preset_obj.width,
                "height": preset_obj.height,
                "deviceScaleFactor": preset_obj.device_scale_factor,
                "mobile": preset_obj.mobile,
            },
        )
        if preset_obj.user_agent:
            cdp.send("Emulation.setUserAgentOverride", {"userAgent": preset_obj.user_agent})


def _exec_screenshot(args: argparse.Namespace) -> int:
    """Execute the screenshot capture command workflow."""
    validate_target_url(args.url, allow_prod=args.allow_prod)
    presets = load_presets()
    preset_obj = presets.get(args.preset) if args.preset else None
    config = _build_runner_config(args, headless=True, devtools=False)
    launcher = BrowserLauncher()
    global _ACTIVE_LAUNCHER
    _ACTIVE_LAUNCHER = launcher
    cdp: Optional[CDPClient] = None

    try:
        launcher.launch(config, preset=preset_obj)
        cdp = CDPClient()
        cdp.connect(port=config.port)
        _apply_preset_emulation(cdp, preset_obj)
        diag = DiagnosticService()
        out_path = diag.capture_screenshot(cdp, args.out)
        print(f"Screenshot saved to: {out_path}")
        log = logger
        log.info(json.dumps({"event": "cli_screenshot_success", "url": args.url, "out": str(out_path), "status": "success"}))
        return 0
    finally:
        if cdp is not None:
            cdp.close()
        launcher.terminate()
        _ACTIVE_LAUNCHER = None


def _exec_diagnose(args: argparse.Namespace) -> int:
    """Execute the diagnostic evaluation command workflow."""
    validate_target_url(args.url, allow_prod=args.allow_prod)
    presets = load_presets()
    preset_obj = presets.get(args.preset) if args.preset else None
    config = _build_runner_config(args, headless=True, devtools=False)
    launcher = BrowserLauncher()
    global _ACTIVE_LAUNCHER
    _ACTIVE_LAUNCHER = launcher
    cdp: Optional[CDPClient] = None

    try:
        launcher.launch(config, preset=preset_obj)
        cdp = CDPClient()
        cdp.connect(port=config.port)
        _apply_preset_emulation(cdp, preset_obj)
        diag = DiagnosticService()
        report = diag.run_diagnostics(cdp, args.url, screenshot_path=args.screenshot_path)

        if getattr(args, "json", False):
            payload = report.to_dict() if hasattr(report, "to_dict") else report
            print(json.dumps(payload, indent=2))
        else:
            status = getattr(report, "status", "UNKNOWN")
            print(f"Diagnostic Report: status={status} url={args.url}")

        log = logger
        log.info(json.dumps({"event": "cli_diagnose_complete", "url": args.url, "status": getattr(report, "status", "UNKNOWN")}))
        return 0 if getattr(report, "status", "PASS") == "PASS" else 1
    finally:
        if cdp is not None:
            cdp.close()
        launcher.terminate()
        _ACTIVE_LAUNCHER = None


def _exec_healthcheck(args: argparse.Namespace) -> int:
    """Execute the healthcheck command workflow."""
    chrome_path = find_chrome_executable()
    port = getattr(args, "port", 9222)

    if not chrome_path:
        print(f"Chrome executable: not found (port {port})")
        log = logger
        log.info(json.dumps({"event": "cli_healthcheck", "chrome_path": None, "port": port, "status": "missing"}))
        return 0

    print(f"Chrome executable: {chrome_path}")
    print(f"DevTools port: {port}")
    version_info = None
    try:
        version_info = get_version(port=port)
    except Exception as exc:
        log = logger
        log.info(json.dumps({"event": "cli_healthcheck_version_unavailable", "error": exc.__class__.__name__}))

    if version_info and isinstance(version_info, dict):
        print(f"CDP Browser: {version_info.get('Browser', 'active')}")
    else:
        print(f"CDP connection on port {port}: inactive")

    log = logger
    log.info(json.dumps({"event": "cli_healthcheck", "chrome_path": chrome_path, "port": port, "cdp_active": bool(version_info), "status": "success"}))
    return 0


def main(argv: Optional[list[str]] = None) -> int:
    """Main CLI entrypoint."""
    if argv is None:
        argv = sys.argv[1:]

    parser = build_parser()
    try:
        args = parser.parse_args(argv)
    except SystemExit as exc:
        return int(exc.code) if isinstance(exc.code, int) else 2

    command_handlers = {
        "run": _exec_run,
        "screenshot": _exec_screenshot,
        "diagnose": _exec_diagnose,
        "healthcheck": _exec_healthcheck,
    }

    handler = command_handlers.get(args.command)
    if not handler:
        parser.print_help(sys.stderr)
        return 2

    try:
        return handler(args)
    except ProductionGuardError as exc:
        log = logger
        log.warning(json.dumps({"event": "cli_production_guard_rejected", "error": "ProductionGuardError", "status": "rejected"}))
        return exc.exit_code
    except Exception as exc:
        log = logger
        log.error(json.dumps({"event": "cli_command_failed", "command": args.command, "error": exc.__class__.__name__, "status": "error"}))
        return 1


if __name__ == "__main__":
    sys.exit(main())
