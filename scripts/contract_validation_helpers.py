"""Hardened stdlib field, list, numeric bounds, and status enum validators for subagent contracts."""

import math
from typing import Any

VALID_STATUS_VALUES: frozenset[str] = frozenset(
    {
        "ok",
        "completed",
        "done",
        "pass",
        "passed",
        "fail",
        "failed",
        "blocked",
        "needs_clarification",
        "escalation_required",
        "waiting_hitl",
        "clarification_needed",
        "error",
        "green",
        "red",
        "pending",
    }
)

STRING_LIST_FIELDS: frozenset[str] = frozenset(
    {
        "contract_files",
        "modified_files",
        "acceptance_criteria",
        "open_questions",
        "mandatory_conditions",
        "risk_mitigations",
        "non_goals",
        "tested_endpoints",
        "canonical_signatures",
        "supported_patterns",
        "deprecated_patterns",
        "files_modified",
        "files_created",
        "data_models",
        "dbml_files",
        "mermaid_diagram_paths",
        "target_services",
    }
)

RISK_SCORE_FIELDS: tuple[str, ...] = ("roi_score", "ux_score", "scalability_score")


def _expects_str(expected: Any) -> bool:
    if expected is str:
        return True
    return isinstance(expected, tuple) and str in expected


def _validate_string_field(key: str, val: Any, expected: Any, role: str) -> tuple[bool, str]:
    if not _expects_str(expected):
        return True, ""
    if isinstance(val, str) and not val.strip():
        return False, f"🛡️ HARNESS CONTRACT GATE: Field '{key}' in {role} payload must be a non-empty string."
    return True, ""


def _validate_string_list_field(key: str, val: Any, role: str) -> tuple[bool, str]:
    if key not in STRING_LIST_FIELDS or not isinstance(val, list):
        return True, ""
    for idx, item in enumerate(val):
        if not isinstance(item, str) or not item.strip():
            return (
                False,
                f"🛡️ HARNESS CONTRACT GATE: Field '{key}[{idx}]' in {role} payload must be a non-empty string.",
            )
    return True, ""


def _validate_risk_scores(role: str, target: dict) -> tuple[bool, str]:
    if role != "risk-evaluator":
        return True, ""
    for field in RISK_SCORE_FIELDS:
        if field not in target:
            continue
        val = target[field]
        if isinstance(val, bool) or not isinstance(val, (int, float)):
            return False, f"🛡️ HARNESS CONTRACT GATE: '{field}' in risk-evaluator must be numeric (0.0-10.0)."
        numeric = float(val)
        if not math.isfinite(numeric) or not (0.0 <= numeric <= 10.0):
            return False, f"🛡️ HARNESS CONTRACT GATE: '{field}' in risk-evaluator must be between 0.0 and 10.0."
    return True, ""


def _validate_status_enum(role: str, target: dict, role_types: dict) -> tuple[bool, str]:
    if "status" not in target:
        return True, ""
    if "status" not in role_types and not isinstance(target.get("status"), str):
        return True, ""
    raw_status = target["status"]
    if not isinstance(raw_status, str) or raw_status.strip().lower() not in VALID_STATUS_VALUES:
        return False, f"🛡️ HARNESS CONTRACT GATE: Invalid status '{raw_status}' in {role} payload."
    return True, ""


def _resolve_role_types(role: str, schema_types: dict) -> dict:
    if not isinstance(schema_types, dict):
        return {}
    if role in schema_types and isinstance(schema_types[role], dict):
        return schema_types[role]
    return schema_types


def validate_strict_schema_fields(role: str, target: dict, schema_types: dict) -> tuple[bool, str]:
    """Enforce strict non-empty strings, list[str] items, numeric score bounds, and status enum."""
    if not isinstance(target, dict):
        return False, f"🛡️ HARNESS CONTRACT GATE: {role} payload must be a JSON object."
    role_types = _resolve_role_types(role, schema_types)
    for key, val in target.items():
        ok, reason = _validate_string_field(key, val, role_types.get(key), role)
        if not ok:
            return False, reason
        ok, reason = _validate_string_list_field(key, val, role)
        if not ok:
            return False, reason
    ok, reason = _validate_risk_scores(role, target)
    if not ok:
        return False, reason
    return _validate_status_enum(role, target, role_types)
