#!/usr/bin/env python3
"""
Non-destructive symlink installer for orchestrAR runtime deployment.
Backs up pre-existing non-symlink files/directories before creating symlinks.
"""

import argparse
import os
import shutil
import time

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


def install_symlinks(repo: str, target: str) -> None:
    """Deploys symlinks from repo to target directory with automatic backup of non-symlinks."""
    os.makedirs(target, exist_ok=True)
    backup_dir = os.path.join(target, "backups", str(int(time.time())))

    for item in ITEMS:
        src = os.path.join(repo, item)
        dst = os.path.join(target, item)
        if os.path.lexists(dst) and not os.path.islink(dst):
            os.makedirs(backup_dir, exist_ok=True)
            shutil.move(dst, os.path.join(backup_dir, item))
        elif os.path.islink(dst):
            os.unlink(dst)
        if os.path.exists(src):
            os.symlink(src, dst)


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Deploy orchestrAR symlinks to target directory"
    )
    parser.add_argument("--repo", required=True, help="Source repository root path")
    parser.add_argument(
        "--target", required=True, help="Target deployment directory path"
    )
    args = parser.parse_args()
    install_symlinks(os.path.abspath(args.repo), os.path.abspath(args.target))


if __name__ == "__main__":
    main()
