#!/usr/bin/env python3
"""EPIC-1 Slice 1.2 tests: product-lead contract, hardened validation, and pydantic_contracts."""

import sys
import unittest
from pathlib import Path
from unittest.mock import patch

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))


class TestProductLeadAndHardenedContracts(unittest.TestCase):
    """Tests for product-lead L1 schema and hardened stdlib validation."""

    def test_product_lead_exists_in_l1_schemas_and_types(self) -> None:
        from scripts.subagent_contracts import L1_SCHEMAS, L1_SCHEMA_TYPES

        expected_keys = [
            "prd_path",
            "requirements_summary",
            "open_questions",
            "acceptance_criteria",
            "status",
        ]
        self.assertIn("product-lead", L1_SCHEMAS)
        self.assertEqual(L1_SCHEMAS["product-lead"], expected_keys)
        self.assertIn("product-lead", L1_SCHEMA_TYPES)
        self.assertEqual(
            L1_SCHEMA_TYPES["product-lead"],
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

        bad_ce = {
            "code_changes": "   ",
            "test_verdict": "green",
            "modified_files": ["scripts/a.py"],
            "status": "completed",
        }
        ok, _ = validate_contract_payload("code-engineer", bad_ce)
        self.assertFalse(ok)

        bad_tb = {
            "test_file": "tests/test_x.py",
            "test_status": "RED",
            "expected_failure_reason": "  \t ",
        }
        ok_tb, _ = validate_contract_payload("test-builder", bad_tb)
        self.assertFalse(ok_tb)

    def test_rejects_non_string_items_inside_typed_lists(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        bad_ce = {
            "code_changes": "Added gateway",
            "test_verdict": "green",
            "modified_files": [123],
            "status": "completed",
        }
        ok, _ = validate_contract_payload("code-engineer", bad_ce)
        self.assertFalse(ok)

        bad_ra = {
            "feature_name": "Fast-Path CLI",
            "business_goal": "Zero-token deterministic commands",
            "acceptance_criteria": ["ok", 42],
            "non_goals": ["GUI"],
        }
        ok_ra, _ = validate_contract_payload("requirements-analyst", bad_ra)
        self.assertFalse(ok_ra)

    def test_risk_evaluator_score_bounds_validation(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        valid_risk = {
            "verdict": "APPROVE",
            "roi_score": 8.5,
            "ux_score": 0.0,
            "scalability_score": 10.0,
            "mandatory_conditions": ["Add unit tests"],
        }
        ok, reason = validate_contract_payload("risk-evaluator", valid_risk)
        self.assertTrue(ok, reason)

        for bad_patch in ({"roi_score": 11.5}, {"ux_score": -0.1}):
            payload = dict(valid_risk, **bad_patch)
            ok_bad, _ = validate_contract_payload("risk-evaluator", payload)
            self.assertFalse(ok_bad)

    def test_status_enum_validation_rejects_invalid_and_accepts_valid(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        base = {"code_changes": "Implemented slice", "test_verdict": "green", "modified_files": ["scripts/a.py"]}
        ok_bad, _ = validate_contract_payload("code-engineer", {**base, "status": "invalid_magic"})
        self.assertFalse(ok_bad)

        for valid_status in ("completed", "failed", "green", "red", "blocked", "pending"):
            ok_good, reason = validate_contract_payload("code-engineer", {**base, "status": valid_status})
            self.assertTrue(ok_good, f"Expected '{valid_status}' to pass: {reason}")

        ok_err, reason_err = validate_contract_payload("code-engineer", {"status": "error", "error": "boom"})
        self.assertTrue(ok_err, reason_err)

        for esc_status in ("escalation_required", "waiting_hitl", "clarification_needed"):
            esc_payload = {"status": esc_status, "question": "Which auth provider should we target?", "options": ["A", "B"]}
            ok_esc, reason_esc = validate_contract_payload("code-engineer", esc_payload)
            self.assertTrue(ok_esc, f"Expected '{esc_status}' escalation to pass: {reason_esc}")

    def test_existing_valid_tech_researcher_and_modular_coder_pass(self) -> None:
        from scripts.subagent_contracts import validate_contract_payload

        tr_payload = {
            "topic": "SQLite WAL mode",
            "target_version": "3.45",
            "canonical_signatures": ["PRAGMA journal_mode=WAL;"],
            "supported_patterns": ["single writer"],
            "deprecated_patterns": [],
        }
        ok_tr, reason_tr = validate_contract_payload("tech-researcher", tr_payload)
        self.assertTrue(ok_tr, reason_tr)

        mc_payload = {
            "test_status": "GREEN",
            "files_modified": [],
            "files_created": ["scripts/new_mod.py"],
            "line_counts": {"scripts/new_mod.py": 45},
        }
        ok_mc, reason_mc = validate_contract_payload("modular-coder", mc_payload)
        self.assertTrue(ok_mc, reason_mc)


class TestPydanticContractsMirror(unittest.TestCase):
    """Hermetic tests for scripts.pydantic_contracts optional Pydantic v2 mirror."""

    def test_module_imports_cleanly_and_exposes_api(self) -> None:
        from scripts import pydantic_contracts

        self.assertIsInstance(pydantic_contracts.HAS_PYDANTIC, bool)
        self.assertTrue(callable(pydantic_contracts.validate_with_pydantic))
        self.assertTrue(callable(pydantic_contracts.export_json_schemas))

    def test_missing_pydantic_raises_clean_runtime_error_and_empty_schema_export(self) -> None:
        from scripts import pydantic_contracts

        sample = {
            "test_file": "tests/test_x.py",
            "test_status": "RED",
            "expected_failure_reason": "ModuleNotFoundError",
        }
        with patch.object(pydantic_contracts, "HAS_PYDANTIC", False):
            with self.assertRaises(RuntimeError) as ctx_val:
                pydantic_contracts.validate_with_pydantic("test-builder", sample)
            self.assertNotIn("Traceback", str(ctx_val.exception))

            self.assertEqual(pydantic_contracts.export_json_schemas(), {})

    def test_export_and_validate_when_pydantic_available(self) -> None:
        from scripts import pydantic_contracts
        from scripts.subagent_contracts import L1_SCHEMAS, LEAF_SCHEMAS

        if not pydantic_contracts.HAS_PYDANTIC:
            self.skipTest("pydantic extra not installed in current environment")

        schemas = pydantic_contracts.export_json_schemas()
        for role in set(L1_SCHEMAS) | set(LEAF_SCHEMAS):
            self.assertIn(role, schemas)
            self.assertIn("properties", schemas[role])

        validated = pydantic_contracts.validate_with_pydantic(
            "test-builder",
            {
                "test_file": "tests/test_x.py",
                "test_status": "RED",
                "expected_failure_reason": "NotImplementedError",
            },
        )
        self.assertEqual(validated["test_status"], "RED")


if __name__ == "__main__":
    unittest.main()
