"""Validates skills directory consistency, hooks configuration, and compression safety."""

import json
import re
import unittest
from pathlib import Path
import yaml

REPO_ROOT = Path(__file__).resolve().parent.parent
SKILLS_DIR = REPO_ROOT / "skills"
SCRIPTS_DIR = REPO_ROOT / "scripts"
HOOKS_FILE = REPO_ROOT / "hooks.json"
if not HOOKS_FILE.exists():
    HOOKS_FILE = REPO_ROOT / "hooks.json.template"
LOCK_FILE = REPO_ROOT / ".skill-lock.json"

VALID_SYSTEM_TOOLS = {
    "ask_question",
    "view_file",
    "read_file",
    "write_to_file",
    "replace_file_content",
    "write_file",
    "edit_file",
    "run_command",
    "send_message",
    "invoke_subagent",
    "list_dir",
    "call_mcp_tool",
    "read_resource",
    "list_resources",
    "manage_task",
    "search_web",
    "read_url_content",
    "schedule",
    "Bash",
    "bash",
    "terminal",
    "execute_command",
    "run_terminal_command",
    "execute_bash",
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


class TestSkillsIntegrity(unittest.TestCase):
    def test_skill_lock_file_validity(self):
        if LOCK_FILE.exists():
            data = json.loads(LOCK_FILE.read_text(encoding="utf-8"))
            self.assertIsInstance(
                data, (dict, list), ".skill-lock.json must contain JSON object or list"
            )

    def test_all_skill_directories_have_valid_skill_md(self):
        skill_dirs = [
            d for d in SKILLS_DIR.iterdir() if d.is_dir() and not d.name.startswith(".")
        ]
        self.assertGreater(len(skill_dirs), 0, "Expected at least 1 skill directory")

        for sdir in skill_dirs:
            skill_md = sdir / "SKILL.md"
            self.assertTrue(
                skill_md.exists(), f"Skill directory '{sdir.name}' is missing SKILL.md"
            )

            meta, body = parse_frontmatter(skill_md)
            self.assertIn(
                "name", meta, f"Skill '{sdir.name}' missing 'name' in frontmatter"
            )
            self.assertIn(
                "description",
                meta,
                f"Skill '{sdir.name}' missing 'description' in frontmatter",
            )
            self.assertEqual(
                meta["name"],
                sdir.name,
                f"Skill frontmatter name '{meta['name']}' != dir '{sdir.name}'",
            )
            self.assertGreater(
                len(meta["description"].strip()),
                0,
                f"Skill '{sdir.name}' has empty description",
            )

    def test_hooks_json_scripts_exist_and_matchers_valid(self):
        self.assertTrue(HOOKS_FILE.exists(), "hooks.json must exist in project root")
        data = json.loads(HOOKS_FILE.read_text(encoding="utf-8"))
        self.assertIsInstance(data, dict)

        for gate_name, gate_cfg in data.items():
            if not isinstance(gate_cfg, dict):
                continue
            for event_name, event_entries in gate_cfg.items():
                if not isinstance(event_entries, list):
                    continue
                for entry in event_entries:
                    if "matcher" in entry:
                        matcher_str = entry["matcher"]
                        tools = matcher_str.split("|")
                        for tool in tools:
                            self.assertIn(
                                tool,
                                VALID_SYSTEM_TOOLS,
                                f"Invalid tool '{tool}' in matcher for {gate_name} -> {event_name}",
                            )

                    hooks = entry.get("hooks", []) if "hooks" in entry else [entry]
                    for hook in hooks:
                        cmd = hook.get("command", "")
                        match = re.search(
                            r"\.agents/scripts/([a-zA-Z0-9_\-]+\.py)", cmd
                        )
                        if match:
                            script_file = match.group(1)
                            target_path = SCRIPTS_DIR / script_file
                            self.assertTrue(
                                target_path.exists(),
                                f"Script '{script_file}' referenced in {gate_name} does not exist in scripts/",
                            )

    def test_core_skills_registered_in_skill_lock(self):
        self.assertTrue(
            LOCK_FILE.exists(), ".skill-lock.json must exist in project root"
        )
        data = json.loads(LOCK_FILE.read_text(encoding="utf-8"))
        registered_skills = set(data.get("skills", {}).keys())
        skill_dirs = {
            d.name
            for d in SKILLS_DIR.iterdir()
            if d.is_dir() and not d.name.startswith(".")
        }

        purged_skills = {
            "caveman",
            "cavecrew",
            "caveman-commit",
            "caveman-compress",
            "caveman-help",
            "caveman-review",
            "caveman-stats",
            "find-skills",
            "find-docs",
        }

        self.assertEqual(
            len(registered_skills),
            16,
            f"Expected exactly 16 registered skills in .skill-lock.json, got {len(registered_skills)}",
        )
        self.assertEqual(
            len(skill_dirs),
            16,
            f"Expected exactly 16 skill directories in skills/, got {len(skill_dirs)}",
        )
        self.assertEqual(
            registered_skills,
            skill_dirs,
            "Skills in .skill-lock.json do not match skills/ directories",
        )

        for skill in purged_skills:
            self.assertNotIn(
                skill,
                registered_skills,
                f"Purged skill '{skill}' must not be present in .skill-lock.json",
            )
            self.assertNotIn(
                skill,
                skill_dirs,
                f"Purged skill '{skill}' must not be present in skills/",
            )


if __name__ == "__main__":
    unittest.main()
