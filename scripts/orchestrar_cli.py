#!/usr/bin/env python3
"""Root CLI entrypoint (`orchestrar`) routing fast-path, ticker/replay, and ambiguity gate."""

from __future__ import annotations

import argparse
import inspect
import json
import os
import sys
from pathlib import Path
from typing import Any
from unittest.mock import patch

_REPO_ROOT = Path(__file__).resolve().parent.parent
if str(_REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(_REPO_ROOT))

from scripts.fast_path_gateway import match_fast_path
from scripts.telemetry_manager import emit_telemetry


def _build_parser() -> argparse.ArgumentParser:
    """Create argument parser for orchestrar root CLI."""
    parser = argparse.ArgumentParser(prog="orchestrar", description="orchestrAR Runtime Governance CLI")
    parser.add_argument("--status", action="store_true", help="Show live SQLite WAL harness status")
    parser.add_argument("--ticker", action="store_true", help="Run visibility ticker")
    parser.add_argument("--once", action="store_true", help="Run ticker once and exit")
    parser.add_argument("--watch", action="store_true", help="Watch live telemetry updates")
    parser.add_argument("--replay", nargs="?", const="__USE_SESSION_ID__", default=None, metavar="SESSION_ID", help="Replay session events")
    parser.add_argument("--session-id", default=None, help="Session ID filter")
    parser.add_argument("--db", "--db-path", dest="db_path", default=None, help="Path to harness SQLite database")
    parser.add_argument("--json", action="store_true", help="Emit JSON output")
    parser.add_argument("--autonomous", action="store_true", help="Set ORCHESTRAR_MODE=autonomous")
    parser.add_argument("--interactive", action="store_true", help="Set ORCHESTRAR_MODE=interactive")
    parser.add_argument("prompt", nargs="*", help="Fast-path command or natural-language prompt")
    return parser


def _resolve_mode(args: argparse.Namespace) -> str:
    """Resolve execution mode from CLI flags or ORCHESTRAR_MODE environment."""
    if args.autonomous:
        return "autonomous"
    if args.interactive:
        return "interactive"
    return os.environ.get("ORCHESTRAR_MODE", "interactive")


def _emit_fast_path(res: dict[str, Any], as_json: bool) -> int:
    """Print fast-path result as JSON or formatted text and return exit_code."""
    if as_json:
        print(json.dumps(res, indent=2))
    elif res.get("output"):
        print(res["output"])
    return int(res.get("exit_code", 0))


def _build_ticker_argv(args: argparse.Namespace) -> list[str]:
    """Build argument vector compatible with scripts.visibility_ticker.main."""
    ticker_argv: list[str] = []
    if args.once:
        ticker_argv.append("--once")
    if args.watch:
        ticker_argv.append("--watch")
    if args.replay is not None:
        ticker_argv.append("--replay")
        sid = args.session_id if args.replay == "__USE_SESSION_ID__" else args.replay
        if sid:
            ticker_argv.extend(["--session-id", sid])
    elif args.session_id:
        ticker_argv.extend(["--session-id", args.session_id])
    if args.db_path:
        ticker_argv.extend(["--db", args.db_path])
    if args.json:
        ticker_argv.append("--json")
    return ticker_argv


def _run_ticker_or_replay(args: argparse.Namespace) -> int:
    """Delegate --ticker or --replay to scripts.visibility_ticker.main."""
    ticker_argv = _build_ticker_argv(args)
    try:
        from scripts.visibility_ticker import main as ticker_main
    except ImportError:
        fallback = match_fast_path("status", db_path=args.db_path)
        return _emit_fast_path(fallback, args.json)
    params = inspect.signature(ticker_main).parameters
    env_updates = {"HARNESS_STATE_DB": str(args.db_path)} if args.db_path else {}
    with patch.dict(os.environ, env_updates, clear=False):
        if params:
            code = ticker_main(ticker_argv)
        else:
            with patch.object(sys, "argv", ["visibility_ticker.py", *ticker_argv]):
                code = ticker_main()
    return int(code) if isinstance(code, int) else 0


def _invoke_grill_gate(prompt: str, mode: str, args: argparse.Namespace) -> dict[str, Any] | None:
    """Invoke scripts.grill_me_gate.check_grill_me_gate if available."""
    try:
        from scripts.grill_me_gate import check_grill_me_gate
    except ImportError:
        return None
    payload = {"session_id": args.session_id or "cli-session", "prompt": prompt}
    params = inspect.signature(check_grill_me_gate).parameters
    kwargs: dict[str, Any] = {"mode": mode}
    if "db_path" in params and args.db_path:
        kwargs["db_path"] = args.db_path
    env_updates: dict[str, str] = {"ORCHESTRAR_MODE": mode}
    if args.db_path:
        env_updates["HARNESS_STATE_DB"] = str(args.db_path)
    with patch.dict(os.environ, env_updates, clear=False):
        return check_grill_me_gate(payload, **kwargs)


def _handle_unmatched_prompt(prompt: str, mode: str, args: argparse.Namespace) -> int:
    """Check ambiguity gate for natural-language prompts and print clean guidance."""
    gate = _invoke_grill_gate(prompt, mode, args)
    if gate is None:
        msg = "Prompt did not match a 0-token shortcut; route through orchestrar agentic session."
        return _emit_fast_path({"output": msg, "exit_code": 0, "rule": "agentic_guidance"}, args.json)
    denied = gate.get("decision") == "deny" or gate.get("allowed") is False
    if denied:
        reasons = "; ".join(str(r) for r in gate.get("reasons", []) if r) or "Clarification required before execution."
        out = f"Clarification required (ambiguity gate): {reasons}"
        return _emit_fast_path({"output": out, "exit_code": 1, "rule": "grill_me_deny", **gate}, args.json)
    out = "Prompt cleared ambiguity gate; ready for orchestrar agentic dispatch."
    return _emit_fast_path({"output": out, "exit_code": 0, "rule": "grill_me_allow", **gate}, args.json)


def main(argv: list[str] | None = None) -> int:
    """CLI entrypoint for orchestrar."""
    args = _build_parser().parse_args(argv)
    mode = _resolve_mode(args)
    if args.status:
        code = _emit_fast_path(match_fast_path("status", db_path=args.db_path), args.json)
    elif args.ticker or args.replay is not None:
        code = _run_ticker_or_replay(args)
    else:
        prompt = " ".join(args.prompt).strip()
        if not prompt:
            code = _emit_fast_path(match_fast_path("help", db_path=args.db_path), args.json)
        else:
            fp = match_fast_path(prompt, db_path=args.db_path)
            code = _emit_fast_path(fp, args.json) if fp.get("matched") else _handle_unmatched_prompt(prompt, mode, args)
    emit_telemetry("orchestrar_cli.exit", {"mode": mode, "exit_code": code}, status="ok" if code == 0 else "warn")
    return code


if __name__ == "__main__":
    raise SystemExit(main())
