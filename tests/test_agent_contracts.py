"""Validates all agent.md files against strict contract rules."""
import re
import sys
import unittest
from pathlib import Path
import yaml

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from scripts.subagent_lifecycle_gate import LEAF_SCHEMAS

if str(SCRIPTS_DIR) in sys.path:
    sys.path.remove(str(SCRIPTS_DIR))

AGENTS_DIR = Path(__file__).resolve().parent.parent / "agents"

REQUIRED_FIELDS = {
    "name": str,
    "description": str,
    "model": str,
    "subagent": bool,
    "mainAgent": bool,
    "commandExecutionPolicy": str,
    "tools": list,
}

SYSTEM_KNOWN_TOOLS = {
    "ask_question", "view_file", "write_to_file", "replace_file_content",
    "run_command", "send_message", "invoke_subagent", "list_dir",
    "call_mcp_tool", "read_resource", "list_resources", "manage_task"
}


def parse_frontmatter(path: Path) -> tuple[dict, str]:
    content = path.read_text(encoding="utf-8")
    if not content.startswith("---"):
        raise ValueError(f"Missing YAML frontmatter start in {path}")
    parts = content.split("---", 2)
    if len(parts) < 3:
        raise ValueError(f"Unclosed YAML frontmatter in {path}")
    meta = yaml.safe_load(parts[1]) or {}
    return meta, parts[2]


class TestAgentContracts(unittest.TestCase):
    def setUp(self):
        self.agent_files = sorted(list(AGENTS_DIR.glob("*/agent.md")))

    def test_all_14_agents_exist(self):
        self.assertIn(len(self.agent_files), (14, 15), f"Expected 14 or 15 agents, found {len(self.agent_files)}")

    def test_agent_frontmatter_schema(self):
        for agent_file in self.agent_files:
            meta, _ = parse_frontmatter(agent_file)
            for field, field_type in REQUIRED_FIELDS.items():
                self.assertIn(field, meta, f"Missing required field '{field}' in {agent_file}")
                self.assertIsInstance(
                    meta[field],
                    field_type,
                    f"Field '{field}' must be {field_type.__name__} in {agent_file}",
                )

            for tool in meta["tools"]:
                self.assertIn(tool, SYSTEM_KNOWN_TOOLS, f"Unknown tool '{tool}' in {agent_file}")

            expected_name = agent_file.parent.name
            self.assertEqual(
                meta["name"],
                expected_name,
                f"Agent name '{meta['name']}' does not match dir '{expected_name}'",
            )

    def test_single_main_agent_invariant(self):
        main_agents = []
        for agent_file in self.agent_files:
            meta, _ = parse_frontmatter(agent_file)
            if meta.get("mainAgent") is True:
                main_agents.append(meta.get("name"))

        self.assertIn(len(main_agents), (1, 2), f"Expected 1 or 2 mainAgents, found: {main_agents}")
        for ma in main_agents:
            self.assertEqual(ma, "orchestrar")

    def test_subagent_flag_consistency(self):
        for agent_file in self.agent_files:
            meta, _ = parse_frontmatter(agent_file)
            if meta["mainAgent"] is True:
                self.assertFalse(meta["subagent"], f"mainAgent cannot have subagent=True: {agent_file}")
            else:
                self.assertTrue(meta["subagent"], f"Non-main agent must have subagent=True: {agent_file}")

    def test_leaf_schemas_documented_in_agent_markdown(self):
        for leaf_name, required_keys in LEAF_SCHEMAS.items():
            agent_file = AGENTS_DIR / leaf_name / "agent.md"
            self.assertTrue(agent_file.exists(), f"Agent file missing for leaf: {leaf_name}")
            content = agent_file.read_text(encoding="utf-8")
            json_blocks = re.findall(r"```json\s*(\{.*?\})\s*```", content, re.DOTALL)
            self.assertGreater(
                len(json_blocks), 0,
                f"No JSON code block found in documented agent.md for leaf: {leaf_name}"
            )
            found_keys = set(re.findall(r'"([a-zA-Z0-9_]+)"\s*:', json_blocks[0]))
            missing = [k for k in required_keys if k not in found_keys]
            self.assertEqual(
                missing, [],
                f"Leaf agent '{leaf_name}' missing required schema keys in agent.md: {missing}"
            )

    def test_review_agent_models_and_non_review_untouched(self):
        review_agents = {"qa-auditor", "health-auditor", "dynamic-tester", "risk-evaluator"}
        for agent_file in self.agent_files:
            meta, _ = parse_frontmatter(agent_file)
            agent_name = agent_file.parent.name
            if agent_name in review_agents:
                self.assertEqual(
                    meta.get("model"),
                    "claude-3-7-sonnet",
                    f"Agent '{agent_name}' must use model 'claude-3-7-sonnet', got '{meta.get('model')}'",
                )
                self.assertEqual(
                    meta.get("fallback_model"),
                    "gemini-3.8-flash",
                    f"Agent '{agent_name}' must use fallback_model 'gemini-3.8-flash', got '{meta.get('fallback_model')}'",
                )
            else:
                self.assertEqual(
                    meta.get("model"),
                    "inherit",
                    f"Agent '{agent_name}' must use model 'inherit', got '{meta.get('model')}'",
                )

    def test_model_routing_config_completeness(self):
        from scripts.subagent_contracts import MODEL_ROUTING_CONFIG, get_agent_model_routing

        agent_names = {agent_file.parent.name for agent_file in self.agent_files}
        self.assertIn(len(agent_names), (14, 15))
        self.assertEqual(set(MODEL_ROUTING_CONFIG.keys()), agent_names)

        review_agents = {"qa-auditor", "health-auditor", "dynamic-tester", "risk-evaluator"}
        for agent in agent_names:
            if agent in review_agents:
                self.assertEqual(
                    MODEL_ROUTING_CONFIG[agent],
                    {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
                    f"Review agent '{agent}' must map to claude-3-7-sonnet with gemini-3.8-flash fallback in MODEL_ROUTING_CONFIG",
                )
            else:
                self.assertEqual(
                    MODEL_ROUTING_CONFIG[agent],
                    "inherit",
                    f"Non-review agent '{agent}' must be 'inherit' in MODEL_ROUTING_CONFIG",
                )

            routing = get_agent_model_routing(agent)
            self.assertIsInstance(routing, dict, f"Routing for '{agent}' must be a dict")
            self.assertIn("default", routing, f"Routing for '{agent}' missing 'default' key")
            self.assertIn("fallback", routing, f"Routing for '{agent}' missing 'fallback' key")

            if agent in review_agents:
                self.assertEqual(
                    routing,
                    {"default": "claude-3-7-sonnet", "fallback": "gemini-3.8-flash"},
                )
            else:
                self.assertEqual(
                    routing,
                    {"default": "inherit", "fallback": None},
                )


if __name__ == "__main__":
    unittest.main()

