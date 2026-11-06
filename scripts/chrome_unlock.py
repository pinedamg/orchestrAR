#!/usr/bin/env python3
"""
scripts/chrome_unlock.py
Cleans stale Singleton locks and sockets from Chrome DevTools MCP profile.
"""
import os
import signal
import socket
import subprocess
import sys
from pathlib import Path

DEFAULT_PROFILE = Path.home() / ".cache" / "chrome-devtools-mcp" / "chrome-profile"


def is_devtools_active(p_dir: Path) -> bool:
    port_file = p_dir / "DevToolsActivePort"
    if not port_file.exists():
        return False
    try:
        lines = port_file.read_text().splitlines()
        if not lines:
            return False
        port = int(lines[0].strip())
        with socket.create_connection(("127.0.0.1", port), timeout=0.3):
            return True
    except (OSError, socket.error):
        return False
    except Exception as err:
        sys.stderr.write(f"[chrome_unlock] Active check notice: {err}\n")
        return False


def get_process_ppid(pid: int) -> int | None:
    try:
        with open(f"/proc/{pid}/status", "r") as f:
            for line in f:
                if line.startswith("PPid:"):
                    return int(line.split()[1])
    except (FileNotFoundError, OSError, ProcessLookupError):
        pass
    except Exception as err:
        sys.stderr.write(f"[chrome_unlock] /proc read notice: {err}\n")
    try:
        res = subprocess.run(["ps", "-o", "ppid=", "-p", str(pid)], capture_output=True, text=True, check=False)
        if res.returncode == 0 and res.stdout.strip():
            return int(res.stdout.strip().split()[0])
    except (FileNotFoundError, OSError, ValueError):
        pass
    except Exception as err:
        sys.stderr.write(f"[chrome_unlock] ps fallback notice: {err}\n")
    return None


def extract_pid_from_lock(lock_path: Path) -> int | None:
    target = ""
    try:
        if lock_path.is_symlink():
            target = os.readlink(lock_path)
        elif lock_path.is_file():
            target = lock_path.read_text().strip()
    except Exception:
        return None
    candidate = target.rsplit("-", 1)[-1] if "-" in target else target
    if candidate.isdigit():
        val = int(candidate)
        return val if val > 0 else None
    return None


def terminate_pid(pid: int) -> None:
    try:
        os.kill(pid, signal.SIGTERM)
    except ProcessLookupError:
        pass
    except Exception as err:
        sys.stderr.write(f"[chrome_unlock] PID kill error: {err}\n")


def cleanup_singleton_files(p_dir: Path) -> None:
    targets = ("SingletonLock", "SingletonSocket", "SingletonCookie", "DevToolsActivePort")
    for fname in targets:
        f = p_dir / fname
        try:
            if f.is_symlink() or f.exists():
                f.unlink(missing_ok=True)
        except Exception as err:
            sys.stderr.write(f"[chrome_unlock] Unlink error {fname}: {err}\n")


def unlock_chrome_profile(profile_dir: str | Path | None = None) -> bool:
    p_dir = Path(profile_dir) if profile_dir else DEFAULT_PROFILE
    lock = p_dir / "SingletonLock"
    if not (lock.is_symlink() or lock.exists()):
        return False
    if is_devtools_active(p_dir):
        return False
    pid = extract_pid_from_lock(lock)
    if pid is not None:
        try:
            os.kill(pid, 0)
            alive = True
        except (ProcessLookupError, OSError):
            alive = False
        if alive:
            ppid = get_process_ppid(pid)
            if ppid is not None and ppid > 1:
                # Active child of a running process (e.g. MCP node server). Do NOT terminate!
                return False
            # Orphan (ppid == 1 or None): terminate
            terminate_pid(pid)
    cleanup_singleton_files(p_dir)
    return True


def main() -> None:
    target = sys.argv[1] if len(sys.argv) > 1 else None
    unlocked = unlock_chrome_profile(target)
    print(f"Unlocked: {unlocked}")


if __name__ == "__main__":
    main()
