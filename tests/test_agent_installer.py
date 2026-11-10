#!/usr/bin/env python3
"""Tests for Agent Installer, unprovisioned detection, fallback, and gate integration."""

import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
AGENT_INSTALLER_SCRIPT = SCRIPTS_DIR / "agent_installer.py"
SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"

if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

# Requirements 1 & 2: subagent_contracts contracts
from subagent_contracts import (
    AGENT_FALLBACK_MAP,
    RUNTIME_PROVISIONED_AGENTS,
    is_agent_provisioned,
    get_effective_agent_role,
)


class TestSubagentContractsProvisioning(unittest.TestCase):
    """Validates runtime provisioned contracts and deterministic fallback mappings."""

    UNPROVISIONED_EXPECTED = {
        "qa-auditor": "code-engineer",
        "dynamic-tester": "modular-coder",
        "health-auditor": "code-engineer",
        "risk-evaluator": "tech-architect",
    }

    def test_unprovisioned_agents_detection_and_fallback(self):
        for agent, expected_fallback in self.UNPROVISIONED_EXPECTED.items():
            self.assertFalse(
                is_agent_provisioned(agent), f"{agent} must be unprovisioned"
            )
            self.assertEqual(get_effective_agent_role(agent), expected_fallback)
            self.assertEqual(AGENT_FALLBACK_MAP.get(agent), expected_fallback)

    def test_runtime_provisioned_agents_identities(self):
        self.assertEqual(len(RUNTIME_PROVISIONED_AGENTS), 10)
        for unprov in self.UNPROVISIONED_EXPECTED:
            self.assertNotIn(unprov, RUNTIME_PROVISIONED_AGENTS)

        for agent in RUNTIME_PROVISIONED_AGENTS:
            self.assertTrue(is_agent_provisioned(agent), f"{agent} must be provisioned")
            self.assertEqual(get_effective_agent_role(agent), agent)


class TestAgentInstallerCLI(unittest.TestCase):
    """Validates scripts/agent_installer.py CLI options and manifest export."""

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.target_dir = Path(self.temp_dir.name) / "installed_agents"

    def tearDown(self):
        self.temp_dir.cleanup()

    def test_cli_check_detects_4_missing_agents(self):
        proc = subprocess.run(
            [sys.executable, str(AGENT_INSTALLER_SCRIPT), "--check"],
            capture_output=True,
            text=True,
            check=False,
        )
        output = proc.stdout + proc.stderr
        for agent in [
            "qa-auditor",
            "dynamic-tester",
            "health-auditor",
            "risk-evaluator",
        ]:
            self.assertIn(agent, output)

    def test_cli_export_json_manifest(self):
        proc = subprocess.run(
            [sys.executable, str(AGENT_INSTALLER_SCRIPT), "--export-json"],
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"export-json failed: {proc.stderr}")
        data = json.loads(proc.stdout.strip())
        self.assertIn("provisioned", data)
        self.assertIn("unprovisioned", data)
        self.assertEqual(len(data["unprovisioned"]), 4)

    def test_cli_install_provisions_target_directory(self):
        proc = subprocess.run(
            [
                sys.executable,
                str(AGENT_INSTALLER_SCRIPT),
                "--install",
                "--target",
                str(self.target_dir),
            ],
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, f"install failed: {proc.stderr}")
        self.assertTrue(self.target_dir.is_dir())


class TestLifecycleGateFallbackIntegration(unittest.TestCase):
    """Validates subagent_lifecycle_gate handling of unprovisioned spawns."""

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.state_file = Path(self.temp_dir.name) / "state.json"
        self.state_file.write_text("{}", encoding="utf-8")

    def tearDown(self):
        self.temp_dir.cleanup()

    def run_spawn(
        self, caller: str, target_subagent: str, env_extra: dict = None
    ) -> tuple[dict, dict]:
        payload = {
            "conversationId": "test-spawn-fallback",
            "callerRole": caller,
            "toolCall": {
                "name": "invoke_subagent",
                "args": {
                    "Subagents": [
                        {
                            "TypeName": target_subagent,
                            "Prompt": "Execute task verification context with more than 30 chars prompt",
                        }
                    ]
                },
            },
        }
        env = {
            **os.environ,
            "SUBAGENT_STATE_FILE": str(self.state_file),
            **(env_extra or {}),
        }
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), "--pre-tool-spawn"],
            input=json.dumps(payload),
            capture_output=True,
            text=True,
            env=env,
            check=False,
        )
        res = json.loads(proc.stdout.strip())
        state = (
            json.loads(self.state_file.read_text(encoding="utf-8"))
            if self.state_file.exists()
            else {}
        )
        return res, state

    def test_unprovisioned_spawn_applies_fallback_deterministically(self):
        res, state = self.run_spawn(caller="orchestrar", target_subagent="qa-auditor")
        self.assertEqual(res.get("decision"), "allow")
        entry = state.get("test-spawn-fallback", {})
        self.assertEqual(entry.get("role"), "code-engineer")
        self.assertTrue(entry.get("fallback_applied", True))

    def test_unprovisioned_spawn_requires_hitl_when_flag_enabled(self):
        res, state = self.run_spawn(
            caller="orchestrar",
            target_subagent="qa-auditor",
            env_extra={"AGENT_FALLBACK_REQUIRE_HITL": "1"},
        )
        entry = state.get("test-spawn-fallback", {})
        self.assertEqual(entry.get("status"), "waiting_hitl")


if __name__ == "__main__":
    unittest.main()
