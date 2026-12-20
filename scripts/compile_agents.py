#!/usr/bin/env python3
"""Compiler and validator for centralized agent handoff protocol (2026 Edition)."""

import argparse
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
RULES_DIR = REPO_ROOT / "rules"
AGENTS_DIR = REPO_ROOT / "agents"
HANDOFF_FILE = RULES_DIR / "handoff_protocol.md"
WRITE_CAPABLE_AGENTS = frozenset({"modular-coder", "test-builder", "schema-designer", "product-lead"})

PROTOCOL_SNIPPET = """
## Handoff & Turn-Yield Protocol
- Reference: `rules/handoff_protocol.md`
- Rule 1 (Zero-Chatter Spawner): Yield turn immediately upon dispatch with empty response text.
- Rule 2 (Zero Simulation): Absolute ban on generating `<SYSTEM_MESSAGE>`, `[Message]`, `timestamp=`, `sender=UUID`.
- Rule 3 (Typed Leaf Schemas): Subagents communicate via `send_message` with pure JSON adhering to schema.
- Rule 4 (Sanitized Upstream Reception): Quietly parse reactive payload upon wakeup without echoing protocol tags.
""".strip()


def normalize_frontmatter(agent_name: str, content: str) -> str:
    """Ensure CLI-compatible tool names, remove deprecated list_dir, and add permissionMode for writers."""
    if not content.startswith("---"):
        return content
    parts = content.split("---", 2)
    if len(parts) < 3:
        return content
    fm_lines = parts[1].splitlines()
    out_lines: list[str] = []
    tools: list[str] = []
    in_tools = False
    has_perm_mode = any(line.strip().startswith("permissionMode:") for line in fm_lines)

    for line in fm_lines:
        stripped = line.strip()
        if stripped.startswith("tools:"):
            in_tools = True
            out_lines.append(line)
            if (agent_name in WRITE_CAPABLE_AGENTS) and not has_perm_mode:
                out_lines.insert(-1, "permissionMode: acceptEdits")
                has_perm_mode = True
            continue
        if in_tools and stripped.startswith("- "):
            tool = stripped[2:].strip()
            if tool != "list_dir" and tool not in tools:
                tools.append(tool)
            continue
        if in_tools and stripped:
            in_tools = False
        out_lines.append(line)

    alias_map = {
        "view_file": "read_file",
        "write_to_file": "write_file",
        "replace_file_content": "edit_file",
    }
    expanded_tools: list[str] = []
    for t in tools:
        canonical = alias_map.get(t, t)
        if canonical not in expanded_tools:
            expanded_tools.append(canonical)

    final_fm: list[str] = []
    for line in out_lines:
        final_fm.append(line)
        if line.strip().startswith("tools:"):
            for t in expanded_tools:
                final_fm.append(f"  - {t}")

    return "---" + "\n".join(final_fm) + "\n---" + parts[2]


def get_agent_files() -> list[Path]:
    """Find all agent.md files in the repository."""
    if not AGENTS_DIR.is_dir():
        return []
    agents = []
    for d in sorted(AGENTS_DIR.iterdir()):
        if d.is_dir():
            md_file = d / "agent.md"
            if md_file.is_file():
                agents.append(md_file)
    return agents


def agent_has_handoff_protocol(content: str) -> bool:
    """Validate whether the agent file incorporates or references the handoff protocol."""
    has_ref = "rules/handoff_protocol.md" in content or "handoff_protocol.md" in content
    has_rules = "Rule 1" in content and "Rule 2" in content and "Rule 3" in content and "Rule 4" in content
    return has_ref or has_rules


def check_agents() -> int:
    """Validate that all 14 agents reference the handoff protocol."""
    agent_files = get_agent_files()
    if not agent_files:
        sys.stderr.write("No agent definition files found.\n")
        return 1

    missing = []
    for af in agent_files:
        content = af.read_text(encoding="utf-8")
        if not agent_has_handoff_protocol(content):
            missing.append(af.parent.name)

    if missing:
        sys.stderr.write(f"Error: {len(missing)} agents missing centralized handoff protocol: {', '.join(missing)}\n")
        return 1

    print(f"Validation successful: all {len(agent_files)} agents reference handoff protocol.")
    return 0


def compile_agents() -> int:
    """Ensure/update handoff protocol reference in each agent's definition."""
    if not HANDOFF_FILE.is_file():
        sys.stderr.write(f"Protocol rule missing at: {HANDOFF_FILE}\n")
        return 1

    agent_files = get_agent_files()
    updated = 0
    for af in agent_files:
        content = af.read_text(encoding="utf-8")
        new_content = normalize_frontmatter(af.parent.name, content)
        if not agent_has_handoff_protocol(new_content):
            new_content = new_content.rstrip() + "\n\n" + PROTOCOL_SNIPPET + "\n"
        if new_content != content:
            af.write_text(new_content, encoding="utf-8")
            updated += 1

    print(f"Compilation complete: {len(agent_files)} agents verified ({updated} updated).")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="Compile and validate agent definitions.")
    parser.add_argument(
        "--check",
        action="store_true",
        help="Check that all agents reference the centralized handoff protocol.",
    )
    parser.add_argument(
        "--compile",
        action="store_true",
        help="Update agent definitions with handoff protocol reference if missing.",
    )
    args = parser.parse_args()

    if args.check:
        return check_agents()
    return compile_agents()


if __name__ == "__main__":
    sys.exit(main())
