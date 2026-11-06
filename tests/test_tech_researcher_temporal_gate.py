#!/usr/bin/env python3
"""Unit tests for tech-researcher temporal anchoring and freshness validation gates."""
import json
import os
import subprocess
import sys
import tempfile
import unittest
from datetime import datetime
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.append(str(SCRIPTS_DIR))

SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"

import subagent_contracts


class TestTechResearcherTemporalGate(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"

    def tearDown(self):
        self.temp_dir.cleanup()

    def run_gate(self, flag: str, stdin_data: dict | str) -> dict:
        self.assertTrue(
            SUBAGENT_LIFECYCLE_GATE.exists(),
            f"Target script does not exist: {SUBAGENT_LIFECYCLE_GATE}",
        )
        stdin_str = json.dumps(stdin_data) if isinstance(stdin_data, dict) else stdin_data

        env = {
            **os.environ,
            "SUBAGENT_STATE_FILE": str(self.state_file),
            "HARNESS_STATE_DB": str(self.tmp_db),
        }
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), flag],
            input=stdin_str,
            capture_output=True,
            text=True,
            env=env,
            check=False,
        )
        self.assertEqual(
            proc.returncode,
            0,
            f"Gate command failed with return code {proc.returncode}. Stderr: {proc.stderr}",
        )
        return json.loads(proc.stdout.strip())

    def test_validate_tech_researcher_freshness_function_exists(self):
        self.assertTrue(
            hasattr(subagent_contracts, "validate_tech_researcher_freshness"),
            "subagent_contracts must expose validate_tech_researcher_freshness",
        )

    def test_validate_tech_researcher_freshness_rejects_obsolete_years(self):
        validator = getattr(subagent_contracts, "validate_tech_researcher_freshness")
        obsolete_payload = {
            "topic": "Python Async Ecosystem 2024",
            "target_version": "Python 3.11 (2024/2025)",
            "canonical_signatures": ["async def fetch() -> None"],
            "supported_patterns": ["Pattern from 2024 state-of-the-art"],
            "deprecated_patterns": ["Pattern from 2020"],
        }
        valid, reason = validator(obsolete_payload, current_year=2026)
        self.assertFalse(valid)
        self.assertIn("HARNESS TEMPORAL GATE", reason)
        self.assertIn("obsolete year references (< 2026)", reason)
        self.assertIn("Current anchor year is 2026", reason)

    def test_validate_tech_researcher_freshness_accepts_current_and_future_years(self):
        validator = getattr(subagent_contracts, "validate_tech_researcher_freshness")
        fresh_payload = {
            "topic": "Python Async Ecosystem 2026",
            "target_version": "Python 3.13 (2026/2027)",
            "canonical_signatures": ["async def fetch() -> None"],
            "supported_patterns": ["Modern asyncio TaskGroups"],
            "deprecated_patterns": ["asyncio.coroutine from 2020"],
        }
        valid, reason = validator(fresh_payload, current_year=2026)
        self.assertTrue(valid)
        self.assertEqual(reason, "")

    def test_validate_contract_payload_integrates_freshness_for_tech_researcher(self):
        obsolete_payload = {
            "topic": "Testing Trends 2025",
            "target_version": "v1.0 (2025)",
            "canonical_signatures": ["def run(): pass"],
            "supported_patterns": ["State of the art 2025 patterns"],
            "deprecated_patterns": [],
        }
        valid, reason = subagent_contracts.validate_contract_payload(
            "tech-researcher", obsolete_payload
        )
        self.assertFalse(valid)
        self.assertIn("HARNESS TEMPORAL GATE", reason)
        self.assertIn("obsolete year references", reason)

    def test_spawn_tech_researcher_enforces_temporal_anchor_in_prompt(self):
        current_date = datetime.now().strftime("%Y-%m-%d")
        current_year = datetime.now().year
        target_window = f"{current_year}/{current_year + 1}"
        expected_anchor = f"[TEMPORAL ANCHOR: Current Date is {current_date}. Target Window: {target_window}. Years < {current_year} are obsolete.]"

        payload = {
            "conversationId": "conv-temporal-1",
            "callerRole": "tech-architect",
            "toolCall": {
                "name": "invoke_subagent",
                "args": {
                    "Subagents": [
                        {
                            "TypeName": "tech-researcher",
                            "Prompt": "Research best practices and modern ecosystem trends for distributed logging without anchoring.",
                        }
                    ]
                },
            },
        }
        res = self.run_gate("--pre-tool-spawn", payload)
        self.assertEqual(res.get("decision"), "allow")

        if self.state_file.exists():
            state = json.loads(self.state_file.read_text())
            entry = state.get("conv-temporal-1", {})
            stored_prompt = entry.get("prompt") or entry.get("anchored_prompt", "")
            self.assertIn(expected_anchor, stored_prompt)


if __name__ == "__main__":
    unittest.main()
