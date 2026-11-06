#!/usr/bin/env python3
"""
scripts/service_ready.py
Dev server lifecycle and readiness probe wrapper.
"""
import argparse
import json
import os
import signal
import re
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path
from command_safety_gate import check_command_safety


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Service readiness probe and runner")
    parser.add_argument("--port", type=int, default=None, help="Service port")
    parser.add_argument("--host", default="127.0.0.1", help="Service host")
    parser.add_argument("--url", default=None, help="Readiness URL")
    parser.add_argument("--cmd", default=None, help="Command to start server")
    parser.add_argument("--timeout", type=int, default=45, help="Readiness timeout in seconds")
    parser.add_argument("--log-file", default=".dev-server.log", help="Server log file")
    parser.add_argument("--auto-detect", action="store_true", help="Auto detect port")
    parser.add_argument("--check-only", action="store_true", help="Check readiness and exit")
    parser.add_argument("--stop", action="store_true", help="Stop process on port and exit")
    return parser


def detect_port_from_text(text: str) -> int | None:
    patterns = [
        r"--port\s+([0-9]{2,5})",
        r"-p\s+([0-9]{2,5})",
        r"port\s*[:=]\s*([0-9]{2,5})",
        r"PORT\s*=\s*([0-9]{2,5})",
    ]
    for pat in patterns:
        m = re.search(pat, text, re.IGNORECASE)
        if m:
            return int(m.group(1))
    return None


def scan_file_for_port(file_path: Path) -> int | None:
    if not file_path.is_file():
        return None
    try:
        content = file_path.read_text(encoding="utf-8", errors="ignore")
        return detect_port_from_text(content)
    except Exception:
        return None


def auto_detect_port(cmd: str | None = None, cwd: Path | None = None) -> int | None:
    if cmd:
        p = detect_port_from_text(cmd)
        if p:
            return p
    work = cwd or Path.cwd()
    names = ["vite.config.ts", "vite.config.js", "vite.config.mjs", "package.json", "Taskfile.yml", "Taskfile.yaml"]
    for name in names:
        p = scan_file_for_port(work / name)
        if p:
            return p
    for f in work.glob("vite.config.*"):
        p = scan_file_for_port(f)
        if p:
            return p
    return None


def resolve_port(args: argparse.Namespace) -> int:
    port = args.port
    if port is None or args.auto_detect:
        detected = auto_detect_port(args.cmd)
        if detected is not None:
            port = detected
            sys.stderr.write(f"[service_ready] Auto-detected port: {port}\n")
        elif port is None:
            port = 3000
    return port


def is_port_open(host: str, port: int) -> bool:
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            s.settimeout(0.5)
            return s.connect_ex((host, port)) == 0
    except Exception:
        return False


def is_http_ready(url: str) -> bool:
    try:
        req = urllib.request.Request(url, headers={"User-Agent": "service_ready/1.0"})
        with urllib.request.urlopen(req, timeout=1.0) as resp:
            return resp.status < 500
    except urllib.error.HTTPError as err:
        return err.code < 500
    except Exception:
        return False


def read_log_tail(log_path: str, max_lines: int = 25) -> str:
    try:
        p = Path(log_path)
        if not p.exists():
            return ""
        lines = p.read_text(encoding="utf-8", errors="replace").splitlines()
        return "\n".join(lines[-max_lines:])
    except Exception:
        return ""


def stop_port(port: int) -> None:
    my_pid, parent_pid = os.getpid(), os.getppid()
    res = subprocess.run(["lsof", "-ti", f"tcp:{port}"], capture_output=True, text=True)
    for p_str in res.stdout.split():
        if p_str.isdigit() and int(p_str) not in (my_pid, parent_pid):
            try:
                os.kill(int(p_str), signal.SIGKILL)
            except Exception:
                pass
    deadline = time.time() + 1.0
    while time.time() < deadline:
        if not is_port_open("127.0.0.1", port):
            break
        time.sleep(0.1)
    print(json.dumps({"status": "STOPPED", "port": port}))


def handle_process_exit(proc: subprocess.Popen, log_file, log_path: str) -> None:
    try:
        if log_file:
            log_file.flush()
    except Exception:
        pass
    tail = read_log_tail(log_path)
    if tail:
        print(tail)
    sys.stderr.write(f"[service_ready] Process exit (premature exit, code {proc.returncode}):\n{tail}\n")
    sys.exit(1)


def poll_readiness(proc: subprocess.Popen | None, host: str, port: int, url: str, timeout: int, start_time: float, log_file, log_path: str, detached: bool) -> None:
    while time.time() - start_time < timeout:
        if proc and proc.poll() is not None:
            handle_process_exit(proc, log_file, log_path)
        if is_port_open(host, port) and is_http_ready(url):
            elapsed = round(time.time() - start_time, 2)
            print(json.dumps({"status": "READY", "url": url, "port": port, "elapsed_seconds": elapsed, "detached": detached}))
            sys.exit(0)
        time.sleep(0.5)
    tail = read_log_tail(log_path, 25)
    print(json.dumps({"status": "TIMEOUT", "error": f"Timeout after {timeout}s", "logs": tail, "port": port}))
    sys.exit(1)


def launch_cmd_and_wait(args: argparse.Namespace, host: str, port: int, url: str) -> None:
    start_time = time.time()
    proc = None
    log_fp = None
    if args.cmd:
        safe, reason = check_command_safety(args.cmd, is_daemon=True)
        if not safe:
            sys.stderr.write(f"[service_ready] Blocked unsafe command: {reason}\n")
            raise ValueError(f"Command blocked by safety gate: {reason}")
        log_fp = open(args.log_file, "a+", encoding="utf-8")
        proc = subprocess.Popen(args.cmd, shell=True, start_new_session=True, stdout=log_fp, stderr=subprocess.STDOUT)
    poll_readiness(proc, host, port, url, args.timeout, start_time, log_fp, args.log_file, detached=bool(args.cmd))
def main() -> None:
    parser = build_parser()
    args = parser.parse_args()
    port = resolve_port(args)
    url = args.url or f"http://{args.host}:{port}/"
    if args.stop:
        stop_port(port)
        sys.exit(0)
    if args.check_only:
        ready = is_port_open(args.host, port) and is_http_ready(url)
        sys.exit(0 if ready else 1)
    if is_port_open(args.host, port) and is_http_ready(url):
        print(json.dumps({"status": "READY", "url": url, "port": port, "elapsed_seconds": 0.0, "detached": False}))
        sys.exit(0)
    launch_cmd_and_wait(args, args.host, port, url)


if __name__ == "__main__":
    main()
