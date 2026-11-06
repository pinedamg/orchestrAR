"""CLI argument parser configuration for chrome_dev_runner."""

from __future__ import annotations

import argparse
import sys
from typing import Optional

__all__ = ["CustomParser", "build_parser"]


class CustomParser(argparse.ArgumentParser):
    """ArgumentParser that supports option values starting with dashes for --custom-flag."""

    def parse_known_args(
        self,
        args: Optional[list[str]] = None,
        namespace: Optional[argparse.Namespace] = None,
    ) -> tuple[argparse.Namespace, list[str]]:
        raw_args = sys.argv[1:] if args is None else list(args)
        processed: list[str] = []
        i = 0
        while i < len(raw_args):
            if raw_args[i] == "--custom-flag" and i + 1 < len(raw_args):
                processed.append(f"--custom-flag={raw_args[i + 1]}")
                i += 2
            else:
                processed.append(raw_args[i])
                i += 1
        return super().parse_known_args(processed, namespace)


def _build_subparsers(subparsers: argparse._SubParsersAction) -> None:
    """Register all CLI subcommands and their respective arguments."""
    # run subcommand
    run_p = subparsers.add_parser("run", help="Launch Chrome with target URL")
    run_p.add_argument("url", help="Target URL to navigate to")
    run_p.add_argument("--preset", default=None, help="Device emulation preset name")
    run_p.add_argument("--port", type=int, default=9222, help="Remote debugging port")
    run_p.add_argument("--profile", default="default", help="Profile name or isolation strategy")
    run_p.add_argument("--profile-dir", default=None, help="Explicit user data directory path")
    run_p.add_argument("--headless", action="store_true", default=False, help="Launch Chrome in headless mode")
    run_p.add_argument("--allow-prod", action="store_true", default=False, help="Allow production/public hostnames")
    run_p.add_argument("--no-devtools", action="store_true", default=False, help="Do not auto-open DevTools")
    run_p.add_argument("--custom-flag", action="append", default=[], dest="custom_flag", help="Custom Chrome flag")

    # screenshot subcommand
    shot_p = subparsers.add_parser("screenshot", help="Capture screenshot of target URL")
    shot_p.add_argument("url", help="Target URL")
    shot_p.add_argument("--out", default="screenshot.png", help="Output screenshot image path")
    shot_p.add_argument("--preset", default=None, help="Device emulation preset name")
    shot_p.add_argument("--port", type=int, default=9222, help="Remote debugging port")
    shot_p.add_argument("--profile", default="default", help="Profile name")
    shot_p.add_argument("--profile-dir", default=None, help="Explicit profile directory")
    shot_p.add_argument("--allow-prod", action="store_true", default=False, help="Allow production hosts")
    shot_p.add_argument("--custom-flag", action="append", default=[], dest="custom_flag", help="Custom flag")

    # diagnose subcommand
    diag_p = subparsers.add_parser("diagnose", help="Execute CDP diagnostics and report health")
    diag_p.add_argument("url", help="Target URL")
    diag_p.add_argument("--preset", default=None, help="Device emulation preset name")
    diag_p.add_argument("--port", type=int, default=9222, help="Remote debugging port")
    diag_p.add_argument("--profile", default="default", help="Profile name")
    diag_p.add_argument("--profile-dir", default=None, help="Explicit profile directory")
    diag_p.add_argument("--screenshot-path", default=None, help="Optional screenshot destination")
    diag_p.add_argument("--allow-prod", action="store_true", default=False, help="Allow production hosts")
    diag_p.add_argument("--json", action="store_true", default=False, help="Output JSON formatted report")
    diag_p.add_argument("--custom-flag", action="append", default=[], dest="custom_flag", help="Custom flag")

    # healthcheck subcommand
    hc_p = subparsers.add_parser("healthcheck", help="Verify Chrome installation and CDP connectivity")
    hc_p.add_argument("--port", type=int, default=9222, help="Remote debugging port to check")


def build_parser() -> argparse.ArgumentParser:
    """Build and return root argument parser for universal chrome dev runner."""
    parser = CustomParser(
        prog="chrome_dev_runner",
        description="Universal Chrome Dev Runner CLI",
    )
    subparsers = parser.add_subparsers(dest="command", required=True)
    _build_subparsers(subparsers)
    return parser
