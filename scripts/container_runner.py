#!/usr/bin/env python3
"""
Ephemeral Container Runner (Antigravity Harness Sandbox)
Provides isolated Docker/act execution for destructive, untrusted, or E2E validation steps.
Adheres to ETCLOVG (Execution & Verification) and zero root pollution.
"""
import os
import shutil
import subprocess
import sys
from pathlib import Path
from typing import List, Optional, Tuple


class ContainerRunner:
    """Executes commands inside isolated ephemeral Docker containers."""

    def __init__(self, base_image: str = "python:3.11-slim"):
        self.base_image = base_image
        self.docker_bin = shutil.which("docker")
        self.act_bin = shutil.which("act")

    def is_docker_available(self) -> bool:
        if not self.docker_bin:
            return False
        try:
            res = subprocess.run(
                [self.docker_bin, "info"],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=3
            )
            return res.returncode == 0
        except Exception as err:
            sys.stderr.write(f"[ContainerRunner] Docker check failed: {err}\n")
            return False

    def is_act_available(self) -> bool:
        return self.act_bin is not None

    def run_sandboxed_command(
        self,
        command: List[str],
        workdir: Path,
        env_vars: Optional[dict] = None,
        timeout_seconds: int = 120
    ) -> Tuple[int, str, str]:
        """
        Runs command inside an ephemeral container mounting workdir read-only or temporary copy.
        """
        if not self.is_docker_available():
            sys.stderr.write("[ContainerRunner] Docker daemon unavailable, skipping container sandbox.\n")
            return 1, "", "Docker daemon unavailable"

        cmd = [
            self.docker_bin, "run", "--rm",
            "--network", "none",  # network isolation by default
            "-v", f"{workdir.resolve()}:/workspace:ro",
            "--tmpfs", "/tmp:rw,exec,size=256m",
            "--tmpfs", "/root/.cache:rw,size=128m",
            "-w", "/workspace",
            "--memory=512m",
            "--cpus=1.0",
        ]

        if env_vars:
            for k, v in env_vars.items():
                cmd.extend(["-e", f"{k}={v}"])

        cmd.append(self.base_image)
        cmd.extend(command)

        try:
            res = subprocess.run(
                cmd,
                capture_output=True,
                text=True,
                timeout=timeout_seconds
            )
            return res.returncode, res.stdout, res.stderr
        except subprocess.TimeoutExpired:
            return 124, "", f"Sandbox execution timed out after {timeout_seconds}s"
        except Exception as err:
            return 1, "", f"Sandbox invocation error: {err}"


if __name__ == "__main__":
    runner = ContainerRunner()
    print(f"Docker available: {runner.is_docker_available()}")
    print(f"Act available: {runner.is_act_available()}")
