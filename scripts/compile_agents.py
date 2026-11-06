#!/usr/bin/env python3
"""Compiler and validator for centralized agent handoff protocol (2026 Edition)."""

import argparse
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
RULES_DIR = REPO_ROOT / "rules"
AGENTS_DIR = REPO_ROOT / "agents"
HANDOFF_FILE = RULES_DIR / "handoff_protocol.md"

PROTOCOL_SNIPPET = """
## Handoff & Turn-Yield Protocol
- Reference: `rules/handoff_protocol.md`
- Rule 1 (Zero-Chatter Spawner): Yield turn immediately upon dispatch with empty response text.
- Rule 2 (Zero Simulation): Absolute ban on generating `<SYSTEM_MESSAGE>`, `[Message]`, `timestamp=`, `sender=UUID`.
- Rule 3 (Typed Leaf Schemas): Subagents communicate via `send_message` with pure JSON adhering to schema.
- Rule 4 (Sanitized Upstream Reception): Quietly parse reactive payload upon wakeup without echoing protocol tags.
""".strip()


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
    has_rules = (
        "Rule 1" in content
        and "Rule 2" in content
        and "Rule 3" in content
        and "Rule 4" in content
    )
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
        sys.stderr.write(
            f"Error: {len(missing)} agents missing centralized handoff protocol: {', '.join(missing)}\n"
        )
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
        if not agent_has_handoff_protocol(content):
            new_content = content.rstrip() + "\n\n" + PROTOCOL_SNIPPET + "\n"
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
