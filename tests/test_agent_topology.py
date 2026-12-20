"""Validates DAG properties and hierarchy boundaries."""

import sys
import unittest
from pathlib import Path
import yaml

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from scripts.subagent_lifecycle_gate import ALLOWED_SPAWNS

if str(SCRIPTS_DIR) in sys.path:
    sys.path.remove(str(SCRIPTS_DIR))

AGENTS_DIR = Path(__file__).resolve().parent.parent / "agents"

LEAF_WORKERS = {
    "requirements-analyst",
    "tech-researcher",
    "schema-designer",
    "modular-coder",
    "test-builder",
    "dynamic-tester",
    "health-auditor",
    "risk-evaluator",
}

SUPERVISORY_LEADS = {"tech-architect", "code-engineer", "qa-auditor", "product-lead", "sre-operator"}

ROOT_ORCHESTRATORS = {"orchestrar"}
ROOT_ORCHESTRATOR = "orchestrar"


def load_agent_metadata(agent_name: str) -> dict:
    agent_file = AGENTS_DIR / agent_name / "agent.md"
    content = agent_file.read_text(encoding="utf-8")
    parts = content.split("---", 2)
    return yaml.safe_load(parts[1]) or {}


class TestAgentTopology(unittest.TestCase):
    def test_leaf_workers_forbidden_subagent_spawning(self):
        for leaf_name in LEAF_WORKERS:
            agent_file = AGENTS_DIR / leaf_name / "agent.md"
            self.assertTrue(agent_file.exists(), f"Leaf worker {leaf_name} missing agent.md")
            meta = load_agent_metadata(leaf_name)
            tools = meta.get("tools", [])
            self.assertNotIn(
                "invoke_subagent",
                tools,
                f"VIOLATION: Leaf worker '{leaf_name}' has 'invoke_subagent' permission. "
                "Leaf agents must be strictly single-task and cannot spawn subagents.",
            )

    def test_root_orchestrator_boundaries(self):
        for root_name in ROOT_ORCHESTRATORS:
            if not (AGENTS_DIR / root_name).exists():
                continue
            root_meta = load_agent_metadata(root_name)
            tools = root_meta.get("tools", [])
            forbidden = {"write_to_file", "replace_file_content", "write_file", "edit_file"}
            for f in forbidden:
                self.assertNotIn(
                    f,
                    tools,
                    f"Root orchestrator '{root_name}' must not possess code modification tool '{f}'",
                )
            self.assertIn("invoke_subagent", tools, f"Root orchestrator '{root_name}' must possess 'invoke_subagent'")

    def test_hierarchy_coverage_is_complete(self):
        all_expected = {ROOT_ORCHESTRATOR} | SUPERVISORY_LEADS | LEAF_WORKERS
        found_agents = {p.parent.name for p in AGENTS_DIR.glob("*/agent.md")}
        self.assertEqual(
            found_agents,
            all_expected,
            f"Agent roster mismatch. Missing: {all_expected - found_agents}, Extra: {found_agents - all_expected}",
        )

    def test_leads_delegation_capabilities(self):
        delegating_leads = {"tech-architect", "code-engineer", "qa-auditor", "product-lead"}
        for lead in delegating_leads:
            meta = load_agent_metadata(lead)
            tools = meta.get("tools", [])
            self.assertIn(
                "invoke_subagent",
                tools,
                f"Lead '{lead}' must have 'invoke_subagent' to coordinate workers",
            )

    def test_all_agents_use_only_native_supported_tools(self):
        canonical_tools = {
            "ask_question",
            "view_file",
            "read_file",
            "write_to_file",
            "replace_file_content",
            "write_file",
            "edit_file",
            "run_command",
            "invoke_subagent",
            "send_message",
            "list_dir",
            "call_mcp_tool",
        }
        all_expected = {ROOT_ORCHESTRATOR} | SUPERVISORY_LEADS | LEAF_WORKERS
        for agent_name in all_expected:
            meta = load_agent_metadata(agent_name)
            tools = meta.get("tools", [])
            for t in tools:
                self.assertIn(t, canonical_tools, f"Agent '{agent_name}' uses non-canonical tool '{t}'. Allowed tools: {canonical_tools}")

    def test_allowed_spawns_matches_topology(self):
        expected_callers = ROOT_ORCHESTRATORS | SUPERVISORY_LEADS
        self.assertEqual(
            set(ALLOWED_SPAWNS.keys()),
            expected_callers,
            "ALLOWED_SPAWNS callers must match ROOT_ORCHESTRATOR and SUPERVISORY_LEADS exactly",
        )
        for root_name in ROOT_ORCHESTRATORS:
            self.assertEqual(
                ALLOWED_SPAWNS[root_name],
                SUPERVISORY_LEADS,
                f"Root orchestrator '{root_name}' must only spawn supervisory leads",
            )
        lead_targets = set().union(*(ALLOWED_SPAWNS[lead] for lead in SUPERVISORY_LEADS))
        self.assertEqual(
            lead_targets,
            LEAF_WORKERS,
            "Supervisory leads must collectively spawn all and only LEAF_WORKERS",
        )
        for leaf in LEAF_WORKERS:
            self.assertNotIn(
                leaf,
                ALLOWED_SPAWNS,
                f"Leaf worker '{leaf}' must not be a registered caller in ALLOWED_SPAWNS",
            )


if __name__ == "__main__":
    unittest.main()
