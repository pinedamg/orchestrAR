#!/usr/bin/env python3
"""Agent Installer and Provisioning Manager (2026 Edition)."""

import argparse
import json
import shutil
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"

if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

from subagent_contracts import (
    AGENT_FALLBACK_MAP,
    RUNTIME_PROVISIONED_AGENTS,
    is_agent_provisioned,
    get_effective_agent_role,
)


def check_unprovisioned_agents() -> int:
    """Inspect and report unprovisioned agents that rely on fallbacks."""
    unprovisioned = [
        role for role in AGENT_FALLBACK_MAP if not is_agent_provisioned(role)
    ]
    print(f"Found {len(unprovisioned)} unprovisioned agent(s):")
    for role in unprovisioned:
        fallback = get_effective_agent_role(role)
        print(f"  - {role} -> fallback: {fallback}")
    return 0


def export_manifest() -> int:
    """Export JSON manifest with provisioned, unprovisioned, and fallback info."""
    unprovisioned = [
        role for role in AGENT_FALLBACK_MAP if not is_agent_provisioned(role)
    ]
    manifest = {
        "provisioned": sorted(list(RUNTIME_PROVISIONED_AGENTS)),
        "unprovisioned": sorted(unprovisioned),
        "fallbacks": dict(AGENT_FALLBACK_MAP),
    }
    print(json.dumps(manifest, indent=2))
    return 0


def copy_agent_files(src_dir: Path, target_dir: Path) -> int:
    """Copy agent configurations from repository to target directory."""
    if not src_dir.is_dir():
        return 0
    copied = 0
    for item in sorted(src_dir.iterdir()):
        if item.is_dir():
            dest_agent = target_dir / item.name
            dest_agent.mkdir(parents=True, exist_ok=True)
            for cfg in sorted(item.iterdir()):
                if cfg.is_file():
                    shutil.copy2(cfg, dest_agent / cfg.name)
                    copied += 1
    return copied


def install_agents(repo_path: str, target_path: str) -> int:
    """Install and configure agents into target directory."""
    target = Path(target_path).expanduser().resolve()
    repo = Path(repo_path).expanduser().resolve()
    target.mkdir(parents=True, exist_ok=True)
    copied = copy_agent_files(repo / "agents", target)
    print(f"Installed agents into: {target} (copied {copied} files)")
    return 0


def build_arg_parser() -> argparse.ArgumentParser:
    """Construct CLI argument parser for agent installer."""
    parser = argparse.ArgumentParser(
        description="Agent Installer and Provisioning Manager"
    )
    parser.add_argument(
        "--check", action="store_true", help="Check for unprovisioned agents"
    )
    parser.add_argument(
        "--export-json", action="store_true", help="Export JSON manifest"
    )
    parser.add_argument(
        "--install", action="store_true", help="Install agents to target directory"
    )
    parser.add_argument(
        "--target",
        default=str(Path.home() / ".agents"),
        help="Target directory for installed agents",
    )
    parser.add_argument("--repo", default=str(REPO_ROOT), help="Repository root path")
    return parser


def main(argv: list[str] | None = None) -> int:
    """Main entrypoint for agent installer CLI."""
    parser = build_arg_parser()
    args = parser.parse_args(argv)
    if args.check:
        return check_unprovisioned_agents()
    if args.export_json:
        return export_manifest()
    if args.install:
        return install_agents(args.repo, args.target)
    parser.print_help()
    return 0


if __name__ == "__main__":
    sys.exit(main())
