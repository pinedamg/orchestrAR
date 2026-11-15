"""Subagent contracts, schemas, and topology definitions (2026 Edition)."""

import os

ROOT_ORCHESTRATOR_ROLE = os.environ.get("ORCHESTRATOR_ROOT_ROLE", "orchestrar")

ALLOWED_SPAWNS = {
    "orchestrar": {"product-lead", "tech-architect", "code-engineer", "qa-auditor", "sre-operator"},
    "product-lead": {"requirements-analyst", "tech-researcher"},
    "tech-architect": {"schema-designer", "risk-evaluator", "tech-researcher"},
    "code-engineer": {"test-builder", "modular-coder", "tech-researcher", "health-auditor"},
    "qa-auditor": {"dynamic-tester", "health-auditor"},
    "sre-operator": set(),
}

if ROOT_ORCHESTRATOR_ROLE not in ALLOWED_SPAWNS:
    ALLOWED_SPAWNS[ROOT_ORCHESTRATOR_ROLE] = set(ALLOWED_SPAWNS["orchestrar"])

AGENT_FALLBACK_MAP = {
    "qa-auditor": "code-engineer",
    "dynamic-tester": "modular-coder",
    "health-auditor": "code-engineer",
    "risk-evaluator": "tech-architect",
}
RUNTIME_PROVISIONED_AGENTS = {
    "orchestrar",
    "code-engineer",
    "modular-coder",
    "product-lead",
    "requirements-analyst",
    "schema-designer",
    "sre-operator",
    "tech-architect",
    "tech-researcher",
    "test-builder",
}


def is_agent_provisioned(role: str) -> bool:
    return role in RUNTIME_PROVISIONED_AGENTS


def get_effective_agent_role(role: str) -> str:
    if role in RUNTIME_PROVISIONED_AGENTS:
        return role
    return AGENT_FALLBACK_MAP.get(role, role)


LEAF_SCHEMAS = {
    "modular-coder": ["test_status", "files_modified", "files_created", "line_counts"],
    "test-builder": ["test_file", "test_status", "expected_failure_reason"],
    "health-auditor": ["verdict", "automated_audit_status", "violations", "refactoring_required"],
    "dynamic-tester": ["status", "tested_endpoints", "diagnosis"],
    "requirements-analyst": ["feature_name", "business_goal", "acceptance_criteria", "non_goals"],
    "risk-evaluator": ["verdict", "roi_score", "ux_score", "scalability_score", "mandatory_conditions"],
    "schema-designer": ["contract_files", "data_models", "dbml_files", "mermaid_diagram_paths"],
    "tech-researcher": ["topic", "target_version", "canonical_signatures", "supported_patterns", "deprecated_patterns"],
}

LEAF_SCHEMA_TYPES = {
    "modular-coder": {"test_status": str, "files_modified": list, "files_created": list, "line_counts": (dict, int)},
    "test-builder": {"test_file": str, "test_status": str, "expected_failure_reason": str},
    "health-auditor": {
        "verdict": str,
        "automated_audit_status": str,
        "violations": list,
        "refactoring_required": (list, bool, str, type(None)),
    },
    "dynamic-tester": {"status": str, "tested_endpoints": list, "diagnosis": (str, dict)},
    "requirements-analyst": {"feature_name": str, "business_goal": str, "acceptance_criteria": list, "non_goals": list},
    "risk-evaluator": {
        "verdict": str,
        "roi_score": (int, float),
        "ux_score": (int, float),
        "scalability_score": (int, float),
        "mandatory_conditions": list,
    },
    "schema-designer": {"contract_files": list, "data_models": list, "dbml_files": list, "mermaid_diagram_paths": list},
    "tech-researcher": {
        "topic": str,
        "target_version": str,
        "canonical_signatures": list,
        "supported_patterns": list,
        "deprecated_patterns": list,
    },
}


def is_escalation_payload(data: dict) -> bool:
    """Check if message payload is an escalation request from subagent to supervisor."""
    if not isinstance(data, dict):
        return False
    target = data.get("data") if isinstance(data.get("data"), dict) else data
    if not isinstance(target, dict):
        return False
    status = str(target.get("status", "")).lower()
    msg_type = str(target.get("type", "")).lower()
    return status in ("escalation_required", "waiting_hitl", "clarification_needed") or msg_type in ("escalation", "clarification")


def validate_escalation_envelope(data: dict) -> tuple[bool, str]:
    if not isinstance(data, dict):
        return False, "Payload must be JSON object"
    target = data.get("data") if isinstance(data.get("data"), dict) else data
    if not isinstance(target, dict):
        return False, "Payload must be JSON object"
    question = target.get("question")
    if not isinstance(question, str) or len(question.strip()) < 10:
        return False, "🛡️ HARNESS CONTRACT GATE: Escalation envelope question must be a string with >= 10 characters."
    options = target.get("options")
    if not isinstance(options, list) or len(options) < 2:
        return False, "🛡️ HARNESS CONTRACT GATE: Escalation envelope options must be a list with >= 2 items."
    return True, ""


def is_error_payload(data: dict) -> bool:
    if not isinstance(data, dict):
        return False
    target = data.get("data") if isinstance(data.get("data"), dict) else data
    return isinstance(target, dict) and target.get("status") in ("error", "failed") and bool(target.get("error") or target.get("reason"))


def parse_payload() -> tuple[dict, str]:
    import sys, json

    if sys.stdin.isatty():
        return {}, "default"
    raw = sys.stdin.read().strip()
    if not raw:
        return {}, "default"
    try:
        data = json.loads(raw)
        return (
            (data, str(data.get("conversationId") or data.get("conversation_id") or "default"))
            if isinstance(data, dict)
            else ({}, "default")
        )
    except Exception:
        return {}, "default"


def extract_finish_recipient(payload: dict, conv_id: str) -> str:
    tc = payload.get("toolCall") or payload.get("tool_call") or {}
    args = tc.get("args") or payload.get("args") or {}
    sm = payload.get("sourceMetadata") or payload.get("source_metadata") or {}
    for k in ("Recipient", "recipient"):
        if args.get(k) or payload.get(k) or sm.get(k):
            return str(args.get(k) or payload.get(k) or sm.get(k))
    return str(sm.get("parentConversationId") or sm.get("parent_conversation_id") or conv_id)


import json
import re
import time
from typing import Any

try:
    from scripts.contract_validation_helpers import validate_strict_schema_fields
except ImportError:
    from contract_validation_helpers import validate_strict_schema_fields

PROTOCOL_LEAK_PATTERNS = [
    re.compile(r"<\/?SYSTEM_MESSAGE>"),
    re.compile(r"\[Message\]\s+timestamp=[^\s]+"),
    re.compile(r"<\/?recipient>"),
    re.compile(r"SendMessage\s*\("),
    re.compile(r"sender=[a-fA-F0-9\-]{36}", re.IGNORECASE),
    re.compile(r"recipient=[a-fA-F0-9\-]{36}", re.IGNORECASE),
]


def has_protocol_leak(text: str) -> bool:
    """Check if text contains raw subagent protocol control tags or metadata tokens."""
    if not isinstance(text, str):
        text = str(text)
    return any(p.search(text) is not None for p in PROTOCOL_LEAK_PATTERNS)


def sanitize_protocol_leak(text: str) -> str:
    """Deterministically strip protocol control tokens and metadata markers from text."""
    if not isinstance(text, str):
        text = str(text)
    for p in PROTOCOL_LEAK_PATTERNS:
        text = p.sub("", text)
    return text


L1_SCHEMAS = {
    "product-lead": ["prd_path", "requirements_summary", "open_questions", "acceptance_criteria", "status"],
    "tech-architect": ["architecture_plan", "contract_files", "risk_mitigations", "status"],
    "code-engineer": ["code_changes", "test_verdict", "modified_files", "status"],
    "qa-auditor": ["test_suite_status", "coverage_verdict", "regressions_found", "status"],
    "sre-operator": ["action_taken", "target_services", "health_status", "rollback_status", "status"],
}

L1_SCHEMA_TYPES = {
    "product-lead": {
        "prd_path": str,
        "requirements_summary": str,
        "open_questions": list,
        "acceptance_criteria": list,
        "status": str,
    },
    "tech-architect": {"architecture_plan": (str, dict), "contract_files": list, "risk_mitigations": list, "status": str},
    "code-engineer": {"code_changes": (str, list, dict), "test_verdict": str, "modified_files": list, "status": str},
    "qa-auditor": {"test_suite_status": str, "coverage_verdict": str, "regressions_found": (list, bool), "status": str},
    "sre-operator": {
        "action_taken": str,
        "target_services": list,
        "health_status": (str, dict),
        "rollback_status": (str, dict),
        "status": str,
    },
}


def prune_stale_entries(state: dict, max_age: float = 120.0, harness_state_mgr: Any = None) -> dict:
    if not isinstance(state, dict):
        return {}
    now = time.time()
    result = {}
    for cid, entry in state.items():
        if isinstance(entry, dict) and now - entry.get("timestamp", 0) <= max_age:
            result[cid] = entry
        elif harness_state_mgr and hasattr(harness_state_mgr, "clear_subagent_lock"):
            try:
                harness_state_mgr.clear_subagent_lock(cid)
            except Exception as err:
                import sys

                sys.stderr.write(f"[subagent_contracts] Prune lock notice: {err}\n")
    return result


def validate_tech_researcher_freshness(payload_data: dict, current_year: int = None) -> tuple[bool, str]:
    if not isinstance(payload_data, dict):
        return False, "Payload must be a dictionary"
    if current_year is None:
        from datetime import datetime

        current_year = datetime.now().year
    year_pattern = re.compile(r"\b(19\d\d|20\d\d)\b")
    for field in ("topic", "target_version", "canonical_signatures", "supported_patterns"):
        val = payload_data.get(field)
        strings = [val] if isinstance(val, str) else ([x for x in val if isinstance(x, str)] if isinstance(val, (list, tuple, set)) else [])
        for s in strings:
            for match in year_pattern.finditer(s):
                if 1990 <= int(match.group(1)) < current_year:
                    msg = f"🛡️ HARNESS TEMPORAL GATE: tech-researcher payload contains obsolete year references (< {current_year}). Current anchor year is {current_year}."
                    return False, msg
    return True, ""


def _validate_schema_and_types(role: str, target_data: dict, schema_map: dict, type_map: dict) -> tuple[bool, str]:
    missing = [k for k in schema_map[role] if k not in target_data]
    if missing:
        return False, f"🛡️ HARNESS CONTRACT GATE: {role} payload missing required schema keys: {missing}"
    for key, expected_types in type_map.get(role, {}).items():
        if key in target_data and not isinstance(target_data[key], expected_types):
            got_name = type(target_data[key]).__name__
            return False, f"🛡️ HARNESS CONTRACT GATE: Invalid type for '{key}' in {role} payload. Expected {expected_types}, got {got_name}."
    return validate_strict_schema_fields(role, target_data, type_map.get(role, {}))


def validate_contract_payload(role: str, msg_data: any) -> tuple[bool, str]:
    """Validate subagent output schema contract against LEAF and L1 schemas."""
    if role in LEAF_SCHEMAS:
        schema_map, type_map = LEAF_SCHEMAS, LEAF_SCHEMA_TYPES
    elif role in L1_SCHEMAS:
        schema_map, type_map = L1_SCHEMAS, L1_SCHEMA_TYPES
    else:
        return True, ""
    serialized = json.dumps(msg_data) if isinstance(msg_data, dict) else str(msg_data)
    if has_protocol_leak(serialized):
        return False, "🛡️ HARNESS CONTRACT GATE: Subagent output rejected due to raw protocol tags or unparsed meta-tokens."
    if not isinstance(msg_data, dict):
        return False, f"🛡️ HARNESS CONTRACT GATE: {role} response must be valid structured JSON matching schema: {schema_map[role]}"
    target_data = msg_data.get("data") if isinstance(msg_data.get("data"), dict) else msg_data
    if is_error_payload(target_data):
        return True, ""
    if is_escalation_payload(target_data):
        return validate_escalation_envelope(target_data)
    ok, reason = _validate_schema_and_types(role, target_data, schema_map, type_map)
    if not ok:
        return False, reason
    return validate_tech_researcher_freshness(target_data) if role == "tech-researcher" else (True, "")


REVIEW_AGENTS = {"qa-auditor", "health-auditor", "dynamic-tester", "risk-evaluator"}
L2_FAST_LITE_AGENTS = {"modular-coder", "test-builder", "tech-researcher", "requirements-analyst", "schema-designer"}
_L2_MODEL_CFG = {"default": os.environ.get("ORCHESTRAR_L2_MODEL", "gemini-3.8-flash-lite"), "fallback": "gemini-3.8-flash"}

MODEL_ROUTING_CONFIG = {
    "code-engineer": "inherit",
    "dynamic-tester": {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
    "health-auditor": {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
    "modular-coder": dict(_L2_MODEL_CFG),
    "orchestrar": "inherit",
    "product-lead": "inherit",
    "qa-auditor": {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
    "requirements-analyst": dict(_L2_MODEL_CFG),
    "risk-evaluator": {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
    "schema-designer": dict(_L2_MODEL_CFG),
    "sre-operator": "inherit",
    "tech-architect": "inherit",
    "tech-researcher": dict(_L2_MODEL_CFG),
    "test-builder": dict(_L2_MODEL_CFG),
}


if ROOT_ORCHESTRATOR_ROLE not in MODEL_ROUTING_CONFIG:
    MODEL_ROUTING_CONFIG[ROOT_ORCHESTRATOR_ROLE] = "inherit"


def get_agent_model_routing(agent_name: str) -> dict:
    """Return model routing dictionary with 'default' and 'fallback' keys."""
    cfg = MODEL_ROUTING_CONFIG.get(agent_name, "inherit")
    if isinstance(cfg, dict):
        return dict(cfg)
    return {"default": cfg, "fallback": None}
