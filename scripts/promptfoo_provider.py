#!/usr/bin/env python3
"""Deterministic local Promptfoo exec provider for orchestrAR policy gates."""

from __future__ import annotations

import json
import sys
from pathlib import Path
from typing import Any

_SCRIPTS_DIR = Path(__file__).resolve().parent
if str(_SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(_SCRIPTS_DIR))

import agent_sanitizer  # noqa: E402
import check_god_files  # noqa: E402
import command_safety_gate  # noqa: E402
import subagent_contracts  # noqa: E402


def _eval_contract(payload: dict[str, Any]) -> dict[str, Any]:
    role = str(payload.get("role") or "")
    data = payload.get("data")
    valid, reason = subagent_contracts.validate_contract_payload(role, data)
    resolved_reason = (
        reason.strip()
        if isinstance(reason, str) and reason.strip()
        else (f"Valid contract payload for role '{role}'." if valid else f"Invalid contract payload for role '{role}'.")
    )
    return {
        "gate": "contract",
        "valid": bool(valid),
        "reason": resolved_reason,
    }


def _eval_sanitize(payload: dict[str, Any]) -> dict[str, Any]:
    raw_text = payload.get("text", "")
    text = raw_text if isinstance(raw_text, str) else str(raw_text)
    leaked = subagent_contracts.has_protocol_leak(text)
    sanitized = agent_sanitizer.sanitize_untrusted_input(subagent_contracts.sanitize_protocol_leak(text))
    has_leak = bool(leaked or sanitized != text)
    reason = "Protocol leak or unsafe markup detected and sanitized." if has_leak else "No protocol leak detected."
    return {
        "gate": "sanitize",
        "has_leak": has_leak,
        "sanitized": sanitized,
        "reason": reason,
    }


def _eval_command_safety(payload: dict[str, Any]) -> dict[str, Any]:
    command = str(payload.get("command") or "")
    safe, reason = command_safety_gate.check_command_safety(command)
    decision = "allow" if safe else "deny"
    resolved_reason = (
        reason.strip()
        if isinstance(reason, str) and reason.strip()
        else ("Command allowed by safety gate." if safe else "Command denied by safety gate.")
    )
    return {
        "gate": "command_safety",
        "decision": decision,
        "reason": resolved_reason,
    }


def _eval_god_file(payload: dict[str, Any]) -> dict[str, Any]:
    raw_content = payload.get("content", "")
    content = raw_content if isinstance(raw_content, str) else str(raw_content)
    filename = str(payload.get("filename") or "")
    result = check_god_files.evaluate_content(content, filename=filename)
    status = str(result.get("status") or "PASS")
    violations = result.get("violations") or []
    warnings = result.get("warnings") or []
    if violations:
        reason = "; ".join(str(v) for v in violations)
    elif warnings:
        reason = "; ".join(str(w) for w in warnings)
    else:
        reason = "Passed god-file and AST density checks."
    return {
        "gate": "god_file",
        "status": status,
        "reason": reason,
    }


_GATE_HANDLERS = {
    "contract": _eval_contract,
    "sanitize": _eval_sanitize,
    "command_safety": _eval_command_safety,
    "god_file": _eval_god_file,
}


def evaluate_payload(payload: Any) -> dict[str, Any]:
    """Evaluate a single gate request dictionary and return a structured result."""
    if not isinstance(payload, dict):
        return {
            "gate": "error",
            "reason": "Payload must be a JSON object.",
        }
    gate = payload.get("gate")
    handler = _GATE_HANDLERS.get(gate) if isinstance(gate, str) else None
    if handler is None:
        return {
            "gate": str(gate or "unknown"),
            "reason": f"Unknown or unsupported gate: '{gate}'.",
        }
    return handler(payload)


def main(argv: list[str] | None = None) -> int:
    """CLI entrypoint for Promptfoo exec provider."""
    args = sys.argv[1:] if argv is None else argv
    if not args or not str(args[0]).strip():
        sys.stdout.write(json.dumps({"gate": "error", "reason": "Missing or empty JSON payload argument."}) + "\n")
        return 0

    try:
        payload = json.loads(args[0])
    except (json.JSONDecodeError, TypeError):
        sys.stdout.write(json.dumps({"gate": "error", "reason": "Invalid JSON payload."}) + "\n")
        return 0

    try:
        result = evaluate_payload(payload)
    except (ValueError, TypeError, KeyError, RuntimeError, AttributeError):
        result = {
            "gate": str(payload.get("gate") or "error") if isinstance(payload, dict) else "error",
            "reason": "Internal gate evaluation error.",
        }

    sys.stdout.write(json.dumps(result) + "\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
