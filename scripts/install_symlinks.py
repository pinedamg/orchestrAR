#!/usr/bin/env python3
"""
Non-destructive symlink installer for orchestrAR runtime deployment.
Backs up pre-existing non-symlink files/directories before creating symlinks.
"""

from __future__ import annotations

import argparse
import os
import shutil
import time
from pathlib import Path

ITEMS = (
    "agents",
    "scripts",
    "skills",
    "rules",
    "docs",
    "ui",
    "hooks.json",
    ".skill-lock.json",
    "lefthook.yml",
)
GEMINI_ITEMS = ("agents", "rules", "skills", "hooks.json")


def _symlink_items(repo: str, dest_dir: str, items: tuple[str, ...]) -> None:
    os.makedirs(dest_dir, exist_ok=True)
    backup_dir = os.path.join(dest_dir, "backups", str(int(time.time())))
    for item in items:
        src = os.path.join(repo, item)
        dst = os.path.join(dest_dir, item)
        if os.path.lexists(dst) and not os.path.islink(dst):
            os.makedirs(backup_dir, exist_ok=True)
            shutil.move(dst, os.path.join(backup_dir, item))
        elif os.path.islink(dst):
            os.unlink(dst)
        if os.path.exists(src):
            os.symlink(src, dst)


def _ensure_hooks_json(repo: str) -> None:
    hooks_path = Path(repo) / "hooks.json"
    template_path = Path(repo) / "hooks.json.template"
    if not hooks_path.exists() and template_path.is_file():
        home_str = str(Path.home())
        rendered = template_path.read_text(encoding="utf-8").replace("{{HOME}}", home_str).replace("__HOME__", home_str)
        hooks_path.write_text(rendered, encoding="utf-8")


def install_symlinks(repo: str, target: str, gemini_config: str | None = None) -> None:
    """Deploys symlinks from repo to target directory with automatic backup of non-symlinks."""
    _ensure_hooks_json(repo)
    _symlink_items(repo, target, ITEMS)
    if gemini_config:
        _symlink_items(repo, gemini_config, GEMINI_ITEMS)


def main() -> None:
    parser = argparse.ArgumentParser(description="Deploy orchestrAR symlinks to target directory")
    parser.add_argument("--repo", required=True, help="Source repository root path")
    parser.add_argument("--target", required=True, help="Target deployment directory path")
    parser.add_argument(
        "--gemini-config",
        default=None,
        help="Optional Gemini CLI config directory to symlink agents, rules, skills, and hooks.json",
    )
    args = parser.parse_args()
    gemini_cfg = os.path.abspath(args.gemini_config) if args.gemini_config else None
    install_symlinks(os.path.abspath(args.repo), os.path.abspath(args.target), gemini_config=gemini_cfg)


if __name__ == "__main__":
    main()
