#!/usr/bin/env python3
"""EPIC-1 Slice 1.2 RED tests: product-lead schema, strict validation, and pydantic_contracts."""

import importlib
import sys
import types
import unittest
from pathlib import Path
from unittest.mock import patch

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))


def _build_fake_pydantic_module() -> types.ModuleType:
    """Minimal in-memory pydantic v2 stub for offline hermetic validation tests."""
    mod = types.ModuleType("pydantic")

    class ValidationError(ValueError):
        pass

    def ConfigDict(**kwargs):
        return dict(kwargs)

    class _FieldInfo:
        def __init__(self, default=..., **kwargs):
            self.default = default
            self.meta = kwargs

    def Field(default=..., **kwargs):
        return _FieldInfo(default=default, **kwargs)

    def field_validator(*_args, **_kwargs):
        return lambda fn: fn

    def model_validator(*_args, **_kwargs):
        return lambda fn: fn

    class BaseModel:
        model_config = {}

        def __init__(self, **data):
            annotations = getattr(self, "__annotations__", {})
            if self.model_config.get("extra") == "forbid":
                unknown = set(data) - set(annotations)
                if unknown:
                    raise ValidationError(f"Extra inputs are not permitted: {sorted(unknown)}")
            for name, typ in annotations.items():
                attr = getattr(type(self), name, ...)
                if name not in data:
                    if isinstance(attr, _FieldInfo) and attr.default is not ...:
                        data[name] = attr.default
                    elif not isinstance(attr, _FieldInfo) and attr is not ...:
                        data[name] = attr
                    else:
                        raise ValidationError(f"Missing required field: {name}")
                val = data[name]
                if typ is str and (not isinstance(val, str) or not val.strip()):
                    raise ValidationError(f"Invalid string for {name}")
                if isinstance(attr, _FieldInfo):
                    ge, le = attr.meta.get("ge"), attr.meta.get("le")
                    if ge is not None and (isinstance(val, bool) or val < ge):
                        raise ValidationError(f"{name} below ge={ge}")
                    if le is not None and (isinstance(val, bool) or val > le):
                        raise ValidationError(f"{name} above le={le}")
                setattr(self, name, val)
            self._data = dict(data)

        @classmethod
        def model_validate(cls, data):
            if not isinstance(data, dict):
                raise ValidationError("Input must be a dict")
            return cls(**data)

        def model_dump(self):
            return dict(self._data)

        @classmethod
        def model_json_schema(cls):
            props = {k: {"title": k} for k in getattr(cls, "__annotations__", {})}
            return {"title": cls.__name__, "type": "object", "properties": props}

    def create_model(model_name: str, __config__=None, __base__=BaseModel, **field_defs):
        annotations, attrs = {}, {"model_config": __config__ or {"extra": "forbid"}}
        for fname, fdef in field_defs.items():
            if isinstance(fdef, tuple) and len(fdef) == 2:
                annotations[fname], attrs[fname] = fdef[0], fdef[1]
            else:
                annotations[fname] = fdef
        attrs["__annotations__"] = annotations
        return type(model_name, (__base__,), attrs)

    mod.BaseModel = BaseModel
    mod.ConfigDict = ConfigDict
    mod.Field = Field
    mod.ValidationError = ValidationError
    mod.create_model = create_model
    mod.field_validator = field_validator
    mod.model_validator = model_validator
    return mod


class TestSubagentContractsHardened(unittest.TestCase):
    """Tests for product-lead L1 schema and hardened stdlib validation."""

    def test_product_lead_schema_and_types_defined(self) -> None:
        from scripts.subagent_contracts import L1_SCHEMAS, L1_SCHEMA_TYPES

        expected = ["prd_path", "requirements_summary", "open_questions", "acceptance_criteria", "status"]
        self.assertEqual(L1_SCHEMAS.get("product-lead"), expected)
        self.assertEqual(
            L1_SCHEMA_TYPES.get("product-lead"),
            {
                "prd_path": str,
                "requirements_summary": str,
                "open_questions": list,
                "acceptance_criteria": list,
                "status": str,
            },
        )

    def test_rejects_empty_or_whitespace_required_string_fields(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        payload = {
            "prd_path": "  ",
            "requirements_summary": "Define Slice 1.2 contract",
            "open_questions": [],
            "acceptance_criteria": ["Schema registered"],
            "status": "completed",
        }
        ok, _ = validate_contract_payload("product-lead", payload)
        self.assertFalse(ok)

    def test_rejects_non_string_items_in_string_list_fields(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        cases = [
            ("tech-architect", {"architecture_plan": "Plan", "contract_files": [1], "risk_mitigations": ["ok"], "status": "ok"}),
            ("tech-architect", {"architecture_plan": "Plan", "contract_files": ["a.md"], "risk_mitigations": [None], "status": "ok"}),
            ("code-engineer", {"code_changes": "Diff", "test_verdict": "green", "modified_files": [42], "status": "completed"}),
            (
                "product-lead",
                {
                    "prd_path": "docs/p.md",
                    "requirements_summary": "Sum",
                    "open_questions": [99],
                    "acceptance_criteria": ["ok"],
                    "status": "ok",
                },
            ),
            (
                "product-lead",
                {"prd_path": "docs/p.md", "requirements_summary": "Sum", "open_questions": [], "acceptance_criteria": [{}], "status": "ok"},
            ),
            (
                "risk-evaluator",
                {"verdict": "APPROVE", "roi_score": 8.0, "ux_score": 8.0, "scalability_score": 8.0, "mandatory_conditions": [False]},
            ),
        ]
        for role, payload in cases:
            ok, _ = validate_contract_payload(role, payload)
            self.assertFalse(ok, f"Expected non-string list item rejection for {role}")

    def test_risk_evaluator_score_bounds_and_bool_rejection(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        valid = {
            "verdict": "APPROVE",
            "roi_score": 8.5,
            "ux_score": 0.0,
            "scalability_score": 10.0,
            "mandatory_conditions": ["Add tests"],
        }
        ok, reason = validate_contract_payload("risk-evaluator", valid)
        self.assertTrue(ok, reason)

        for bad in ({"roi_score": -0.1}, {"ux_score": 10.1}, {"scalability_score": True}, {"roi_score": False}):
            ok_bad, _ = validate_contract_payload("risk-evaluator", {**valid, **bad})
            self.assertFalse(ok_bad, f"Expected rejection for {bad}")

    def test_status_enum_validation(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        base = {
            "prd_path": "docs/plans/epic1.md",
            "requirements_summary": "Summary",
            "open_questions": [],
            "acceptance_criteria": ["Pass tests"],
        }
        ok_bad, _ = validate_contract_payload("product-lead", {**base, "status": "unknown_status"})
        self.assertFalse(ok_bad)

        for status in ("ok", "completed", "done", "pass", "passed", "fail", "failed", "blocked", "needs_clarification"):
            ok_good, reason = validate_contract_payload("product-lead", {**base, "status": status})
            self.assertTrue(ok_good, f"Expected '{status}' to pass: {reason}")

        esc = {"status": "escalation_required", "question": "Which auth provider should we target?", "options": ["OAuth", "OIDC"]}
        ok_esc, reason_esc = validate_contract_payload("product-lead", esc)
        self.assertTrue(ok_esc, reason_esc)


class TestPydanticContracts(unittest.TestCase):
    """Hermetic tests for scripts.pydantic_contracts optional Pydantic v2 mirror."""

    def test_imports_cleanly_without_pydantic_and_exposes_api(self) -> None:
        from scripts import pydantic_contracts

        self.assertIsInstance(pydantic_contracts.HAS_PYDANTIC, bool)
        self.assertTrue(callable(pydantic_contracts.validate_with_pydantic))
        self.assertTrue(callable(pydantic_contracts.export_json_schemas))

    def test_behavior_when_has_pydantic_is_false(self) -> None:
        from scripts import pydantic_contracts

        sample = {"test_file": "tests/t.py", "test_status": "RED", "expected_failure_reason": "ImportError"}
        with patch.object(pydantic_contracts, "HAS_PYDANTIC", False):
            with self.assertRaises((RuntimeError, ImportError)):
                pydantic_contracts.validate_with_pydantic("test-builder", sample)
            self.assertEqual(pydantic_contracts.export_json_schemas(), {})

    def test_validation_and_schema_export_with_pydantic_or_mock(self) -> None:
        from scripts import pydantic_contracts
        from scripts.subagent_contracts import L1_SCHEMAS, LEAF_SCHEMAS

        valid_tb = {"test_file": "tests/t.py", "test_status": "RED", "expected_failure_reason": "ImportError"}
        extra_tb = {**valid_tb, "unexpected_field": "boom"}

        if pydantic_contracts.HAS_PYDANTIC:
            res = pydantic_contracts.validate_with_pydantic("test-builder", valid_tb)
            self.assertEqual(res["test_status"], "RED")
            with self.assertRaises(Exception):
                pydantic_contracts.validate_with_pydantic("test-builder", extra_tb)
            schemas = pydantic_contracts.export_json_schemas()
            for role in set(LEAF_SCHEMAS) | set(L1_SCHEMAS):
                self.assertIn(role, schemas)
            return

        fake_pydantic = _build_fake_pydantic_module()
        with patch.dict(sys.modules, {"pydantic": fake_pydantic}):
            with patch("importlib.util.find_spec", return_value=object()):
                reloaded = importlib.reload(pydantic_contracts)
                self.assertTrue(reloaded.HAS_PYDANTIC)
                res = reloaded.validate_with_pydantic("test-builder", valid_tb)
                self.assertEqual(res["test_status"], "RED")
                with self.assertRaises(Exception):
                    reloaded.validate_with_pydantic("test-builder", extra_tb)
                schemas = reloaded.export_json_schemas()
                for role in set(LEAF_SCHEMAS) | set(L1_SCHEMAS):
                    self.assertIn(role, schemas)
        importlib.reload(pydantic_contracts)


if __name__ == "__main__":
    unittest.main()
