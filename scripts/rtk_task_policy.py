#!/usr/bin/env python3
"""
RTK Host Rewriter & Context-Aware Task Polling Policy (2026 Edition).
Provides host-aware 'rtk rewrite' integration and dynamic manage_task(status/list)
polling governance based on whether the active session command is finite (IsDaemon=false)
or a background daemon (IsDaemon=true).
"""

import os
import shutil
import subprocess
import sys
import time
from typing import Any, Dict, Optional, Tuple


def rewrite_with_rtk(cmd: str) -> str:
    """If 'rtk' is installed on the host, rewrite supported commands natively via 'rtk rewrite'."""
    if os.environ.get("DISABLE_RTK_REWRITE") == "1" or not cmd or not cmd.strip():
        return cmd
    rtk_bin = shutil.which("rtk")
    if not rtk_bin:
        return cmd
    try:
        proc = subprocess.run(
            [rtk_bin, "rewrite", cmd.strip()],
            capture_output=True,
            text=True,
            timeout=1.5,
            check=False,
        )
        candidate = (proc.stdout or "").strip()
        if proc.returncode in (0, 3) and candidate:
            return candidate
    except Exception as err:
        sys.stderr.write(f"[rtk_task_policy] rtk rewrite notice: {err}\n")
    return cmd


def build_command_overwrite(
    stripped_cmd: str,
    cmd_key: str,
    fallback_rewritten: str,
    is_daemon: bool,
    args: Any,
) -> Optional[Dict[str, Any]]:
    """Builds Antigravity PreToolUse 'overwrite' payload for RTK and synchronous wait optimization."""
    overwrite: Dict[str, Any] = {}
    rtk_rewritten = rewrite_with_rtk(stripped_cmd)
    if rtk_rewritten != stripped_cmd:
        overwrite[cmd_key] = rtk_rewritten
    elif os.environ.get("ALLOW_INPUT_REWRITE") == "1" and fallback_rewritten != stripped_cmd:
        overwrite[cmd_key] = fallback_rewritten

    if not is_daemon and isinstance(args, dict) and "WaitMsBeforeAsync" in args:
        try:
            wait_ms = int(args["WaitMsBeforeAsync"])
            if 0 < wait_ms < 10000:
                overwrite["WaitMsBeforeAsync"] = 10000
        except (ValueError, TypeError) as wait_err:
            sys.stderr.write(f"[rtk_task_policy] WaitMsBeforeAsync parse notice: {wait_err}\n")

    if not overwrite:
        return None

    out_payload: Dict[str, Any] = {"decision": "allow", "overwrite": overwrite}
    if os.environ.get("ALLOW_INPUT_REWRITE") == "1" and cmd_key in overwrite:
        out_payload["updatedInput"] = {"CommandLine": overwrite[cmd_key]}
    return out_payload


def evaluate_smart_task_poll(
    sm: Any,
    conv_id: str,
    task_id: str,
    action: str,
) -> Tuple[bool, str]:
    """
    Context-aware polling policy for manage_task(status/list):
    - Finite commands (IsDaemon=false, tier != 'daemon') running <60s: 0 polls allowed (threshold=1).
      Forces agent to yield turn and await reactive <SYSTEM_MESSAGE> completion.
    - Finite commands running >=60s: 1 diagnostic poll allowed per 60s window (threshold=2).
    - Daemons (IsDaemon=true, tier == 'daemon'): 1 immediate poll allowed per 60s window (threshold=2)
      to inspect startup port/logs, blocking busy-wait loops on poll #2.
    - Unrecorded tasks (e.g., standalone tasks without session run_command): threshold=4 fallback.
    """
    if not sm:
        return False, ""

    task_mode = "unknown"
    elapsed = 0.0
    try:
        conn = sm.get_connection()
        try:
            row = conn.execute(
                """
                SELECT risk_tier, created_at FROM tool_invocations
                WHERE session_id = ? AND tool_name = 'run_command' AND decision = 'allow'
                ORDER BY created_at DESC LIMIT 1;
                """,
                (conv_id,),
            ).fetchone()
            if row:
                tier = str(row["risk_tier"] or "")
                elapsed = max(0.0, time.time() - float(row["created_at"] or 0.0))
                task_mode = "daemon" if tier == "daemon" else "finite"
        finally:
            conn.close()
    except Exception as err:
        sys.stderr.write(f"[rtk_task_policy] Task mode lookup notice: {err}\n")

    if task_mode == "finite" and elapsed < 60.0:
        tripped, _ = sm.check_task_poll_breaker(task_id, conv_id, action, window_seconds=60.0, threshold=1)
        if tripped:
            return True, (
                f"🛡️ HARNESS TASK CIRCUIT BREAKER [FINITE TASK - DO NOT POLL]: Task '{task_id}' is a finite "
                f"command (IsDaemon=false, running {int(elapsed)}s < 60s). Stop calling tools and end your turn — "
                f"Antigravity automatically wakes you via <SYSTEM_MESSAGE> when it finishes "
                f"(or after 60s check once, use HTTP probe/curl, or kill task)."
            )
        return False, ""

    if task_mode == "finite" and elapsed >= 60.0:
        tripped, _ = sm.check_task_poll_breaker(task_id, conv_id, action, window_seconds=60.0, threshold=2)
        if tripped:
            return True, (
                f"🛡️ HARNESS TASK CIRCUIT BREAKER [FINITE TASK]: Repeated manage_task ({action}) polling for "
                f"task '{task_id}' blocked (>= 2 polls in 60s). End turn to await completion, send_input if stuck, "
                f"use HTTP health probe (curl), or kill task."
            )
        return False, ""

    if task_mode == "daemon":
        tripped, _ = sm.check_task_poll_breaker(task_id, conv_id, action, window_seconds=60.0, threshold=2)
        if tripped:
            return True, (
                f"🛡️ HARNESS TASK CIRCUIT BREAKER [DAEMON TASK]: Repeated manage_task ({action}) polling for "
                f"daemon '{task_id}' blocked (>= 2 polls in 60s). Initial startup check already performed; "
                f"use 'scripts/service_ready.py', HTTP health probe (curl), or kill task."
            )
        return False, ""

    tripped, _ = sm.check_task_poll_breaker(task_id, conv_id, action, window_seconds=60.0, threshold=4)
    if tripped:
        return True, (
            f"🛡️ HARNESS TASK CIRCUIT BREAKER: Polling manage_task ({action}) for task '{task_id}' "
            f"exceeded limit (>= 4 polls in 60s). Cease polling; use HTTP health probe (curl) or kill task."
        )
    return False, ""
