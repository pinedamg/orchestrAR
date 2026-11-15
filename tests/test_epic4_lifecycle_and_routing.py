#!/usr/bin/env python3
"""Hermetic RED tests for EPIC-4 lifecycle wiring and L2 fast-lite model routing."""

import importlib
import json
import os
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for path_entry in (REPO_ROOT, SCRIPTS_DIR):
    if str(path_entry) not in sys.path:
        sys.path.insert(0, str(path_entry))

GATE_SCRIPT = SCRIPTS_DIR / "subagent_lifecycle_gate.py"


class TestEpic4LifecycleWiring(unittest.TestCase):
    """Validates PrefixCacheManager and SemanticCircuitBreaker wiring in lifecycle gate."""

    def setUp(self) -> None:
        self.temp_dir = tempfile.TemporaryDirectory()
        tmp = Path(self.temp_dir.name)
        self.state_file = tmp / "pending_subagents.json"
        self.state_db = tmp / "harness_state.db"
        self.telemetry_db = tmp / "harness_telemetry.db"

    def tearDown(self) -> None:
        self.temp_dir.cleanup()

    def _run_gate(self, flag: str, payload: dict) -> dict:
        env = {
            **os.environ,
            "SUBAGENT_STATE_FILE": str(self.state_file),
            "HARNESS_STATE_DB": str(self.state_db),
            "HARNESS_TELEMETRY_DB": str(self.telemetry_db),
        }
        proc = subprocess.run(
            [sys.executable, str(GATE_SCRIPT), flag],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=env,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"Gate failed: {proc.stderr}")
        return json.loads(proc.stdout.strip())

    def _read_state(self) -> dict:
        if not self.state_file.exists():
            return {}
        return json.loads(self.state_file.read_text(encoding="utf-8"))

    def _query_telemetry(self, sql: str, params: tuple = ()) -> list:
        self.assertTrue(self.telemetry_db.exists(), f"Missing telemetry DB: {self.telemetry_db}")
        conn = sqlite3.connect(str(self.telemetry_db))
        conn.row_factory = sqlite3.Row
        try:
            return conn.execute(sql, params).fetchall()
        finally:
            conn.close()

    def test_pre_tool_spawn_records_prefix_cache_events_and_cache_hit(self) -> None:
        def spawn_payload(prompt: str) -> dict:
            return {
                "conversationId": "conv-prefix-1",
                "callerRole": "code-engineer",
                "toolCall": {
                    "name": "invoke_subagent",
                    "args": {"Subagents": [{"TypeName": "modular-coder", "Prompt": prompt}]},
                },
            }

        res_1 = self._run_gate("--pre-tool-spawn", spawn_payload("Implement prefix cache step one cleanly in module."))
        self.assertEqual(res_1["decision"], "allow")
        entry_1 = self._read_state().get("conv-prefix-1", {})
        self.assertTrue(entry_1.get("prefix_hash"), "Expected prefix_hash on lock/state entry")
        self.assertIn("cache_hit", entry_1)

        res_2 = self._run_gate("--pre-tool-spawn", spawn_payload("Implement prefix cache step two cleanly in module."))
        self.assertEqual(res_2["decision"], "allow")
        self.assertTrue(self._read_state().get("conv-prefix-1", {}).get("cache_hit"))

        rows = self._query_telemetry(
            "SELECT prefix_hash, cache_hit FROM prefix_cache_events WHERE session_id = ? ORDER BY created_at ASC;",
            ("conv-prefix-1",),
        )
        self.assertEqual(len(rows), 2)
        self.assertEqual(rows[0]["cache_hit"], 0)
        self.assertEqual(rows[1]["cache_hit"], 1)
        self.assertEqual(rows[0]["prefix_hash"], rows[1]["prefix_hash"])

    def test_pre_tool_spawn_trips_circuit_breaker_on_attempt_three(self) -> None:
        payload = {
            "conversationId": "conv-spawn-loop",
            "callerRole": "code-engineer",
            "toolCall": {
                "name": "invoke_subagent",
                "args": {
                    "Subagents": [
                        {
                            "TypeName": "modular-coder",
                            "Prompt": "Investigate failing authentication middleware token expiry check in auth service",
                        }
                    ]
                },
            },
        }
        for attempt in range(1, 4):
            res = self._run_gate("--pre-tool-spawn", payload)
            if attempt < 3:
                self.assertEqual(res["decision"], "allow", f"Expected allow on attempt {attempt}")
            else:
                self.assertEqual(res["decision"], "deny")

        spans = self._query_telemetry(
            "SELECT failure_code FROM dead_letter_spans WHERE session_id = ?;",
            ("conv-spawn-loop",),
        )
        self.assertGreaterEqual(len(spans), 1)

    def test_pre_tool_check_trips_on_redundant_tool_calls(self) -> None:
        payload = {
            "conversationId": "conv-tool-loop",
            "toolCall": {
                "name": "read_file",
                "args": {"Path": "/workspace/README.md", "StartLine": 1, "EndLine": 40},
            },
        }
        for attempt in range(1, 4):
            res = self._run_gate("--pre-tool-check", payload)
            if attempt < 3:
                self.assertEqual(res["decision"], "allow", f"Expected allow on attempt {attempt}")
            else:
                self.assertEqual(res["decision"], "deny")

        spans = self._query_telemetry(
            "SELECT failure_code FROM dead_letter_spans WHERE session_id = ?;",
            ("conv-tool-loop",),
        )
        self.assertGreaterEqual(len(spans), 1)

    def test_subagent_finish_trips_on_rephrased_non_convergence(self) -> None:
        from scripts.semantic_circuit_breaker import compute_shingle_similarity

        msgs = [
            "Attempting to resolve database connection timeout in worker pool handler without progress iteration alpha",
            "Attempting to resolve database connection timeout in worker pool handler without progress iteration beta",
            "Attempting to resolve database connection timeout in worker pool handler without progress iteration gamma",
        ]
        self.assertGreaterEqual(compute_shingle_similarity(msgs[0], msgs[1]), 0.80)
        self.assertGreaterEqual(compute_shingle_similarity(msgs[1], msgs[2]), 0.80)

        for idx, msg in enumerate(msgs, start=1):
            payload = {
                "conversationId": "conv-finish-loop",
                "toolCall": {"name": "send_message", "args": {"Recipient": "parent-conv", "Message": msg}},
            }
            res = self._run_gate("--subagent-finish", payload)
            if idx < 3:
                self.assertEqual(res["decision"], "allow", f"Expected allow on attempt {idx}")
            else:
                self.assertEqual(res["decision"], "deny")

        spans = self._query_telemetry(
            "SELECT failure_code FROM dead_letter_spans WHERE session_id = ?;",
            ("conv-finish-loop",),
        )
        self.assertGreaterEqual(len(spans), 1)


class TestL2ModelRoutingTiering(unittest.TestCase):
    """Validates L2 fast-lite default routing, env override, and review agent preservation."""

    L2_WORKERS = ("modular-coder", "test-builder", "tech-researcher", "requirements-analyst", "schema-designer")
    REVIEW_AGENTS = ("qa-auditor", "health-auditor", "dynamic-tester", "risk-evaluator")

    def test_l2_workers_default_and_env_override(self) -> None:
        import scripts.subagent_contracts as contracts

        self.addCleanup(lambda: importlib.reload(contracts))
        env_without = {k: v for k, v in os.environ.items() if k != "ORCHESTRAR_L2_MODEL"}
        with mock.patch.dict(os.environ, env_without, clear=True):
            importlib.reload(contracts)
            for role in self.L2_WORKERS:
                self.assertEqual(
                    contracts.get_agent_model_routing(role),
                    {"default": "gemini-3.8-flash-lite", "fallback": "gemini-3.8-flash"},
                )
            for role in self.REVIEW_AGENTS:
                self.assertEqual(
                    contracts.get_agent_model_routing(role),
                    {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
                )

        with mock.patch.dict(os.environ, {"ORCHESTRAR_L2_MODEL": "gemini-3.8-flash-custom"}):
            importlib.reload(contracts)
            for role in self.L2_WORKERS:
                self.assertEqual(
                    contracts.get_agent_model_routing(role),
                    {"default": "gemini-3.8-flash-custom", "fallback": "gemini-3.8-flash"},
                )
            for role in self.REVIEW_AGENTS:
                self.assertEqual(
                    contracts.get_agent_model_routing(role),
                    {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
                )


if __name__ == "__main__":
    unittest.main()
