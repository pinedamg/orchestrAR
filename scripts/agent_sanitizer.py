#!/usr/bin/env python3
"""Sanitizer and structural linter for agent responses."""

import json, re, sys
from typing import Any, Dict, Optional

EMOJI_PATTERN = re.compile(
    r"[\U00010000-\U0010ffff]|[\u20d0-\u20ff]|[\u2300-\u23ff]|[\u2600-\u27bf]|[\u2b00-\u2bff]|[\ufe00-\ufe0f]|[\u200d]"
)
CHATTER_LINE_PATTERNS = re.compile(
    r"^(?:hey\s+boss|sure[!,\.]?|here\s+is|hope\s+this\s+helps|let\s+me\s+know|certainly[!,\.]?|cheers|best\s+regards|hello|hi)[!,\.]?.*$",
    re.IGNORECASE,
)
_ANSI_ESCAPE_RE = re.compile(r"\x1b\[[0-9;]*[A-Za-z]")
_C0_CONTROL_RE = re.compile(r"[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]")
_SMUGGLED_TAG_RE = re.compile(
    r"<\|im_(?:start|end)\|>|</?(?:system|instructions)>|\[/?INST\]|<<?/?SYS>>|"
    r"<tool_call>.*?</tool_call>|call_mcp_tool\s*\([^)]*\)|SendMessage\s*\([^)]*\)",
    re.IGNORECASE | re.DOTALL,
)
_FALLBACK_PROTOCOL_RE = re.compile(
    r"</?(?:SYSTEM_MESSAGE|recipient)>|\[Message\]\s+timestamp=[^\s]+|"
    r"(?:sender|recipient)=[a-fA-F0-9\-]{36}|SendMessage\s*\(",
    re.IGNORECASE,
)


def _strip_protocol_leaks(text: str) -> str:
    """Strip subagent protocol leak patterns reusing subagent_contracts with regex fallback."""
    try:
        from subagent_contracts import sanitize_protocol_leak

        return sanitize_protocol_leak(text)
    except ImportError:
        try:
            from scripts.subagent_contracts import sanitize_protocol_leak

            return sanitize_protocol_leak(text)
        except ImportError:
            return _FALLBACK_PROTOCOL_RE.sub("", text)


def sanitize_untrusted_input(text: str) -> str:
    """Strip ANSI escapes, C0 controls, protocol leaks, and smuggled prompt/tool tags."""
    raw = text if isinstance(text, str) else str(text)
    cleaned = _ANSI_ESCAPE_RE.sub("", raw)
    cleaned = _C0_CONTROL_RE.sub("", cleaned)
    cleaned = _SMUGGLED_TAG_RE.sub("", cleaned)
    cleaned = _strip_protocol_leaks(cleaned)
    if cleaned == raw:
        return raw
    cleaned = re.sub(r"[ \t]{2,}", " ", cleaned)
    return "\n".join(line.strip() for line in cleaned.splitlines()).strip()


def _try_format_json(raw_text: str, label: str = "parse") -> Optional[str]:
    """Helper to cleanly decode and re-serialize formatted JSON."""
    try:
        return json.dumps(json.loads(raw_text), indent=2)
    except Exception as err:
        sys.stderr.write(f"[sanitizer] {label} notice: {err}\n")
        return None


def sanitize_agent_message(text: str) -> str:
    """Sanitizes unicode emojis, strips conversational chatter preambles/suffixes, extracts encapsulated JSON."""
    cleaned = EMOJI_PATTERN.sub("", str(text)).strip()
    m_block = re.search(r"```(?:json)?\s*([\{\[].*?[\}\]])\s*```", cleaned, re.DOTALL)
    if m_block:
        formatted = _try_format_json(m_block.group(1), "block parse")
        if formatted:
            return formatted
    m_raw = re.search(r"([\{\[].*[\}\]])", cleaned, re.DOTALL)
    if m_raw:
        formatted = _try_format_json(m_raw.group(1), "raw parse")
        if formatted:
            return formatted
    lines = [line for line in cleaned.splitlines() if not CHATTER_LINE_PATTERNS.match(line.strip())]
    return "\n".join(lines).strip()


def lint_agent_response(role: str, payload: Any) -> Dict[str, Any]:
    """Validates agent payload against expected schema and returns structured diagnostic dict."""
    try:
        from subagent_contracts import LEAF_SCHEMAS, L1_SCHEMAS
    except ImportError:
        try:
            from scripts.subagent_contracts import LEAF_SCHEMAS, L1_SCHEMAS
        except ImportError:
            LEAF_SCHEMAS = {
                "modular-coder": ["test_status", "files_modified", "files_created", "line_counts"],
                "test-builder": ["test_file", "test_status", "expected_failure_reason"],
            }
            L1_SCHEMAS = {}

    expected_schema: list[str] = []
    if role in LEAF_SCHEMAS:
        expected_schema = list(LEAF_SCHEMAS[role])
    elif role in L1_SCHEMAS:
        expected_schema = list(L1_SCHEMAS[role])

    data = payload
    if isinstance(payload, str):
        try:
            data = json.loads(payload)
        except Exception as err:
            sys.stderr.write(f"[linter] payload json decode notice: {err}\n")
            data = {}
    if isinstance(data, dict) and "data" in data and isinstance(data["data"], dict):
        data = data["data"]

    if not isinstance(data, dict):
        return {
            "status": "rejected",
            "error_code": "SCHEMA_VIOLATION",
            "missing_keys": expected_schema,
            "expected_schema": expected_schema,
            "remediation_hint": "Payload must be a JSON object conforming to schema.",
        }

    missing_keys = [k for k in expected_schema if k not in data]
    if missing_keys:
        return {
            "status": "rejected",
            "error_code": "SCHEMA_VIOLATION",
            "missing_keys": missing_keys,
            "expected_schema": expected_schema,
            "remediation_hint": f"Missing required keys: {', '.join(missing_keys)} for role {role}.",
        }

    return {"status": "accepted", "role": role}
