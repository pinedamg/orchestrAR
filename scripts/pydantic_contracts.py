"""Optional Pydantic v2 contract mirror and JSON Schema exporter (2026 Edition)."""

import importlib.util
from typing import Any, Union

try:
    from scripts.contract_validation_helpers import (
        RISK_SCORE_FIELDS,
        STRING_LIST_FIELDS,
        validate_strict_schema_fields,
    )
    from scripts.subagent_contracts import (
        L1_SCHEMAS,
        L1_SCHEMA_TYPES,
        LEAF_SCHEMAS,
        LEAF_SCHEMA_TYPES,
    )
except ImportError:
    from contract_validation_helpers import (
        RISK_SCORE_FIELDS,
        STRING_LIST_FIELDS,
        validate_strict_schema_fields,
    )
    from subagent_contracts import (
        L1_SCHEMAS,
        L1_SCHEMA_TYPES,
        LEAF_SCHEMAS,
        LEAF_SCHEMA_TYPES,
    )

HAS_PYDANTIC: bool = importlib.util.find_spec("pydantic") is not None
_MISSING_MSG = "Optional 'pydantic' extra is required; install with: pip install 'orchestrar[evals]'"
_MODELS_CACHE: tuple[int, dict[str, Any]] | None = None


def _all_role_specs() -> dict[str, tuple[list[str], dict[str, Any]]]:
    specs: dict[str, tuple[list[str], dict[str, Any]]] = {}
    for role, fields in L1_SCHEMAS.items():
        specs[role] = (fields, L1_SCHEMA_TYPES.get(role, {}))
    for role, fields in LEAF_SCHEMAS.items():
        specs[role] = (fields, LEAF_SCHEMA_TYPES.get(role, {}))
    return specs


def _resolve_union_type(expected: tuple[Any, ...]) -> Any:
    mapped: list[Any] = []
    for item in expected:
        if item is type(None):
            mapped.append(type(None))
        elif item is dict:
            mapped.append(dict[str, Any])
        elif item is list:
            mapped.append(list[Any])
        else:
            mapped.append(item)
    return Union[tuple(mapped)]


def _map_field_spec(role: str, field: str, expected: Any, field_fn: Any) -> tuple[Any, Any]:
    if role == "risk-evaluator" and field in RISK_SCORE_FIELDS:
        return (float, field_fn(..., ge=0.0, le=10.0))
    if expected is str:
        return (str, field_fn(..., min_length=1))
    if expected is list:
        list_type = list[str] if field in STRING_LIST_FIELDS else list[Any]
        return (list_type, field_fn(...))
    if isinstance(expected, tuple):
        return (_resolve_union_type(expected), field_fn(...))
    return (expected or Any, field_fn(...))


def _build_role_model(
    role: str,
    fields: list[str],
    role_types: dict[str, Any],
    pydantic_mod: Any,
) -> Any:
    model_name = "".join(part.capitalize() for part in role.split("-")) + "Contract"
    cfg = pydantic_mod.ConfigDict(extra="forbid")
    field_defs = {field: _map_field_spec(role, field, role_types.get(field, Any), pydantic_mod.Field) for field in fields}
    return pydantic_mod.create_model(model_name, __config__=cfg, **field_defs)


def _get_models() -> dict[str, Any]:
    global _MODELS_CACHE
    if not HAS_PYDANTIC:
        raise RuntimeError(_MISSING_MSG)
    import pydantic

    if _MODELS_CACHE is not None and _MODELS_CACHE[0] == id(pydantic):
        return _MODELS_CACHE[1]
    models = {role: _build_role_model(role, fields, role_types, pydantic) for role, (fields, role_types) in _all_role_specs().items()}
    _MODELS_CACHE = (id(pydantic), models)
    return models


def validate_with_pydantic(role: str, data: dict) -> dict:
    """Validate payload using optional Pydantic v2 mirror and return normalized dict."""
    models = _get_models()
    if role not in models:
        raise RuntimeError(f"Unknown contract role: '{role}'.")
    if not isinstance(data, dict):
        raise ValueError(f"Invalid payload for role '{role}': expected dictionary.")
    role_types = L1_SCHEMA_TYPES.get(role) or LEAF_SCHEMA_TYPES.get(role, {})
    ok, reason = validate_strict_schema_fields(role, data, role_types)
    if not ok:
        raise ValueError(reason)
    import pydantic

    try:
        model = models[role].model_validate(data)
    except (pydantic.ValidationError, ValueError, TypeError):
        raise ValueError(f"Contract validation failed for role '{role}'.") from None
    return model.model_dump()


def export_json_schemas() -> dict[str, dict]:
    """Export JSON Schemas for all L1 and LEAF subagent contract models."""
    if not HAS_PYDANTIC:
        return {}
    models = _get_models()
    return {role: model.model_json_schema() for role, model in models.items()}
