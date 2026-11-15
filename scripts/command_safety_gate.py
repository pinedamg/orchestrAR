#!/usr/bin/env python3
"""
Command Safety Gate (2026 Edition)
PreToolUse Hook for run_command/Bash/terminal/execute_command. Blocks destructive filesystem, git, SQL, disk patterns,
enforces sudo -A (askpass) usage, and blocks foreground dev servers.
"""

import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

if os.environ.get("EXTERNAL_AGENT_MANAGED") == "1":
    sys.exit(0)

try:
    from subagent_contracts import ROOT_ORCHESTRATOR_ROLE
except Exception as import_err:
    sys.stderr.write(f"[command_safety_gate] Fallback root role notice: {import_err}\n")
    ROOT_ORCHESTRATOR_ROLE = os.environ.get("ORCHESTRATOR_ROOT_ROLE", "orchestrar")

SHELL_TOOL_MATCHER_REGEX = re.compile(r"^(?:run_command|Bash|bash|terminal|execute_command|run_terminal_command|execute_bash)$")

FOREGROUND_DEV_SERVER_REGEX = re.compile(
    r"(?:^|[;&|]\s*|\b(?:rtk(?:\s+proxy)?|sudo\s+-A|nohup|exec)\s+|(?:[A-Za-z_][A-Za-z0-9_]*=\S+\s+)*)"
    r"(?:flutter\s+run\b|(?:npx\s+|bunx\s+|yarn\s+|pnpm\s+)?vite(?:\s+dev)?\b|cargo\s+watch\b|"
    r"(?:npx\s+)?nodemon\b|(?:python3?\s+-m\s+)?flask\s+run\b|(?:docker\s+compose|docker-compose)\s+up\b|"
    r"(?:npx\s+)?next\s+dev\b|(?:npm|pnpm|bun)\s+(?:run\s+)?(?:dev|start)\b|\byarn\s+(?:dev|start)\b|rails\s+s(?:erver)?\b|task\s+dev\b)"
)

SHELL_BACKGROUND_OPERATOR_REGEX = re.compile(r"(?<!&)&(?!\S)")
DOCKER_DETACHED_FLAG_REGEX = re.compile(r"(?:^|\s)(?:-[a-zA-Z]*d[a-zA-Z]*|--detach)(?:\s|$)")
SLEEP_POLL_REGEX = re.compile(r"\bsleep\s+\d+\s*(?:&&|;|\|)")
AD_HOC_SERVER_REGEX = re.compile(r"\bpython3?\s+-m\s+http\.server\b")

DESTRUCTIVE_PATTERNS = [
    re.compile(r"\brm\s+-[a-zA-Z]*(?:[rR][a-zA-Z]*[fF]|[fF][a-zA-Z]*[rR])[a-zA-Z]*\b"),
    re.compile(
        r"\brm\s+.*?(?:-[a-zA-Z]*[rR][a-zA-Z]*\b\s+.*?-[a-zA-Z]*[fF][a-zA-Z]*\b|-[a-zA-Z]*[fF][a-zA-Z]*\b\s+.*?-[a-zA-Z]*[rR][a-zA-Z]*\b)"
    ),
    re.compile(
        r"\brm\s+.*?(?:--recursive\b.*?--force\b|--force\b.*?--recursive\b|-[a-zA-Z]*[rR][a-zA-Z]*\b.*?--force\b|--force\b.*?(?:-[a-zA-Z]*[rR][a-zA-Z]*\b)|--recursive\b.*?(?:-[a-zA-Z]*[fF][a-zA-Z]*\b)|-[a-zA-Z]*[fF][a-zA-Z]*\b.*?--recursive\b)"
    ),
    re.compile(r"\bgit\s+reset\s+--hard\b"),
    re.compile(r"\bgit\s+clean\s+-[a-zA-Z]*f"),
    re.compile(r"\b(DROP\s+DATABASE|TRUNCATE\s+TABLE|DROP\s+SCHEMA.*CASCADE)\b", re.IGNORECASE),
    re.compile(r"\b(mkfs|dd\s+if=.*of=/dev/)\b"),
    re.compile(r"\bchmod\s+-[a-zA-Z]*R\s+777\s+/\b"),
    re.compile(r"\bchmod\s+-[a-zA-Z]*R\s+777\s+/(?:\s|$)"),
]

DEPENDENCY_TAMPERING_PATTERNS = [
    re.compile(
        r"(?:node\s+-e|python3?\s+-c|sed\s+-i|perl\s+-p).*?(?:node_modules|\.next|vendor|\.git)",
        re.IGNORECASE,
    ),
    re.compile(
        r"(?:touch|echo|cat|printf).*?>+.*?(?:node_modules|\.next|vendor|\.git)",
        re.IGNORECASE,
    ),
]

INTERACTIVE_BLOCK_PATTERNS = [
    re.compile(r"\bgh\s+pr\s+checks\b.*?--watch\b", re.IGNORECASE),
    re.compile(r"\b(?:jest|vitest)\b.*?(?:--watch|-w\b)", re.IGNORECASE),
    re.compile(r"\b(?:npm|yarn|pnpm)\s+test\b.*?--watch\b", re.IGNORECASE),
]

HIJACK_PATTERNS = [
    re.compile(r"\$\(\s*(?:curl|wget|fetch)\b", re.IGNORECASE),
    re.compile(r"`\s*(?:curl|wget|fetch)\b", re.IGNORECASE),
    re.compile(r"\|\s*(?:ba|z|da)?sh\b", re.IGNORECASE),
]

HITL_COMMAND_PATTERNS = [
    re.compile(r"(?:^|[;&|]\s*|\b(?:rtk|sudo)\s+(?:-[a-zA-Z0-9-]+\s+)*)gh\s+pr\s+(?:merge|close)\b"),
    re.compile(r"(?:^|[;&|]\s*|\b(?:rtk|sudo)\s+(?:-[a-zA-Z0-9-]+\s+)*)git\s+(?:-C\s+\S+\s+)*push\b[^;&|]*?\b(?:main|master)\b"),
    re.compile(r"(?:^|[;&|]\s*|\b(?:rtk|sudo)\s+(?:-[a-zA-Z0-9-]+\s+)*)coolify\b"),
    re.compile(r"(?:^|[;&|]\s*|\b(?:rtk|sudo)\s+(?:-[a-zA-Z0-9-]+\s+)*)(?:npx\s+)?wrangler\s+(?:deploy|delete)\b"),
    re.compile(
        r"(?:^|[;&|]\s*|\b(?:rtk|sudo)\s+(?:-[a-zA-Z0-9-]+\s+)*)(?:rails|bundle\s+exec\s+rails)\s+db:(?:migrate|rollback|reset|drop|schema:load)\b"
    ),
    re.compile(r"(?:^|[;&|]\s*|\b(?:rtk|sudo)\s+(?:-[a-zA-Z0-9-]+\s+)*)(?:npx\s+)?prisma\s+migrate\b"),
]

FORCE_PUSH_PATTERN = re.compile(r"\bgit\s+push\s+.*(?:\s--force\b|\s-f\b)|\bgit\s+push\s+(?:--force\b|-f\b)")
SUDO_PATTERN = re.compile(r"\bsudo\b")
SUDO_ASKPASS_PATTERN = re.compile(r"\bsudo\s+(?:-[a-zA-Z]*A|-A\b)")

READONLY_DIAGNOSTIC_PATTERNS = [
    re.compile(
        r"(?:^|[;&|]\s*|\b(?:rtk|sudo\s+-A)\s+|(?:CI=true\s+GIT_PAGER=cat\s+PAGER=cat\s+))git\s+(?:-[a-zA-Z0-9-]+\s+|--[a-zA-Z0-9-]+(?:=\S+)?\s+)*(?:status|diff|log)\b"
    ),
    re.compile(r"(?:^|[;&|]\s*|\b(?:rtk|sudo\s+-A)\s+)ls\b"),
]


def strip_quoted_strings(cmd: str) -> str:
    """Replace contents inside single or double quotes with empty quotes so text arguments don't trigger command patterns."""

    def replacer(match):
        prefix = cmd[: match.start()].rstrip()
        if prefix.endswith("-c") or prefix.endswith("-e"):
            return match.group(0)
        quote = match.group(1)
        return quote + quote

    return re.sub(r"""(['"])(?:\\.|(?!\1).)*\1""", replacer, cmd)


def is_diagnostic_command(cmd: str) -> bool:
    unquoted = strip_quoted_strings(cmd.strip())
    return any(p.search(unquoted) for p in READONLY_DIAGNOSTIC_PATTERNS)


def classify_and_check_command(cmd: str, is_daemon: bool = False, caller_role: str | None = None) -> tuple[str, bool, str, str]:
    """Returns (risk_tier, is_safe, reason, rewritten_cmd). Tiers: 'low', 'medium', 'critical'."""
    if not isinstance(cmd, str) or not cmd.strip():
        return "low", True, "", cmd

    stripped = cmd.strip()
    unquoted = strip_quoted_strings(stripped)
    crit_prefix = "🛡️ COMMAND SAFETY GATE [CRITICAL]:"

    if SLEEP_POLL_REGEX.search(unquoted):
        return (
            "critical",
            False,
            f"{crit_prefix} Sleep polling blocked: {cmd}. Use 'scripts/service_ready.py' for readiness checks.",
            cmd,
        )

    if AD_HOC_SERVER_REGEX.search(unquoted):
        return (
            "critical",
            False,
            f"{crit_prefix} Blocked ad-hoc static server: {cmd}. Use managed dev server or 'scripts/service_ready.py'.",
            cmd,
        )

    if FOREGROUND_DEV_SERVER_REGEX.search(unquoted):
        is_docker = "docker compose" in unquoted or "docker-compose" in unquoted
        docker_detached = is_docker and bool(DOCKER_DETACHED_FLAG_REGEX.search(unquoted))
        has_bg_op = bool(SHELL_BACKGROUND_OPERATOR_REGEX.search(unquoted))
        if not (is_daemon or has_bg_op or docker_detached):
            return (
                "critical",
                False,
                f"{crit_prefix} Blocked foreground dev server command: {cmd}. Dev servers must be run with 'scripts/service_ready.py' or in background with '&', '-d', or IsDaemon=true.",
                cmd,
            )

    if any(p.search(unquoted) for p in DESTRUCTIVE_PATTERNS):
        return (
            "critical",
            False,
            f"{crit_prefix} Blocked destructive command pattern in: {cmd}. Execute manually in terminal if intended.",
            cmd,
        )

    if any(p.search(stripped) for p in HIJACK_PATTERNS):
        return (
            "critical",
            False,
            f"{crit_prefix} Blocked shell hijack/remote pipe pattern in: {cmd}.",
            cmd,
        )

    if any(p.search(unquoted) for p in DEPENDENCY_TAMPERING_PATTERNS):
        return (
            "critical",
            False,
            f"{crit_prefix} Blocked dependency/build artifact tampering in: {cmd}.",
            cmd,
        )

    if any(p.search(unquoted) for p in INTERACTIVE_BLOCK_PATTERNS):
        return (
            "critical",
            False,
            f"{crit_prefix} Blocked hanging/interactive process or watcher loop in: {cmd}. Use one-shot/daemon options.",
            cmd,
        )

    root_roles = {"orchestrar", "mpineda", ROOT_ORCHESTRATOR_ROLE}
    if FORCE_PUSH_PATTERN.search(unquoted) and "--force-with-lease" not in stripped:
        if not (caller_role and caller_role in root_roles):
            return (
                "critical",
                False,
                f"{crit_prefix} Blocked destructive force-push in: {cmd}. Use --force-with-lease or execute manually.",
                cmd,
            )

    if SUDO_PATTERN.search(unquoted) and not SUDO_ASKPASS_PATTERN.search(unquoted):
        return (
            "medium",
            False,
            f"🛡️ COMMAND SAFETY GATE [MEDIUM]: 'sudo' must include '-A' (askpass) to prevent terminal hanging: {cmd}.",
            stripped,
        )

    if SUDO_PATTERN.search(unquoted):
        return "medium", True, "", stripped

    rewritten = stripped
    if stripped.startswith(("git ", "npm test", "pytest")) and not stripped.startswith("CI=true"):
        rewritten = f"CI=true GIT_PAGER=cat PAGER=cat {stripped}"

    return "low", True, "", rewritten


def check_command_safety(cmd: str, is_daemon: bool = False, caller_role: str | None = None) -> tuple[bool, str]:
    _, safe, reason, _ = classify_and_check_command(cmd, is_daemon=is_daemon, caller_role=caller_role)
    return safe, reason


def is_destructive(cmd: str) -> bool:
    safe, _ = check_command_safety(cmd)
    return not safe


def main():
    try:
        raw = "" if sys.stdin.isatty() else sys.stdin.read().strip()
        if not raw:
            print(
                json.dumps(
                    {
                        "decision": "deny",
                        "reason": "COMMAND SAFETY GATE: Failed to parse command safely",
                    }
                )
            )
            return

        payload = json.loads(raw)
        tool_call = payload.get("toolCall") or payload.get("tool_call") or {}
        tool_name = tool_call.get("name") or payload.get("tool_name") or payload.get("toolName")
        if tool_name and not SHELL_TOOL_MATCHER_REGEX.match(str(tool_name).strip()):
            print(json.dumps({"decision": "allow"}))
            return

        args = tool_call.get("args") or payload.get("args") or payload
        cmd, cmd_key = "", "CommandLine"
        for src in (args, payload if isinstance(payload, dict) else {}):
            if cmd:
                break
            for key in ("CommandLine", "commandLine", "command", "cmd", "input"):
                val = src.get(key)
                if isinstance(val, str) and val.strip():
                    cmd, cmd_key = val, key
                    break

        is_daemon = any(
            bool(src[k]) for src in (args, payload) if isinstance(src, dict) for k in ("IsDaemon", "isDaemon", "is_daemon") if k in src
        )
        if not cmd.strip():
            print(json.dumps({"decision": "allow"}))
            return

        caller_role = payload.get("callerRole") or payload.get("caller_role")
        tier, safe, reason, rewritten = classify_and_check_command(cmd, is_daemon=is_daemon, caller_role=caller_role)
        session_id = payload.get("conversationId") or payload.get("conversation_id") or "global"
        import hashlib

        stripped_cmd = cmd.strip()
        cmd_hash = hashlib.sha256(stripped_cmd.encode("utf-8")).hexdigest()[:16]

        test_pat = re.compile(
            r"\b(?:npm\s+test|vitest|jest|pytest|python3?\s+-m\s+unittest|bundle\s+exec\s+(?:rake|rails)\s+test|rails\s+test|rake\s+test|cargo\s+test|go\s+test|make\s+test)\b",
            re.IGNORECASE,
        )
        recorded_tier = "daemon" if (safe and is_daemon) else ("test" if (safe and test_pat.search(stripped_cmd)) else tier)

        sm = payload.get("sourceMetadata") or payload.get("source_metadata") or {}
        parent_id = sm.get("parentConversationId") or sm.get("parent_conversation_id")
        is_subagent = bool(parent_id or (caller_role and caller_role not in {"orchestrar", "mpineda", ROOT_ORCHESTRATOR_ROLE}))
        unquoted_cmd = strip_quoted_strings(stripped_cmd)
        requires_hitl = (safe and any(p.search(unquoted_cmd) for p in HITL_COMMAND_PATTERNS)) or bool(
            FORCE_PUSH_PATTERN.search(unquoted_cmd)
        )
        hitl_approved = True

        try:
            from harness_state import HarnessStateManager

            mgr = HarnessStateManager()
            if requires_hitl and is_subagent:
                mgr.record_tool_invocation(session_id, "run_command", cmd_hash, "hitl", "deny")
                print(
                    json.dumps(
                        {
                            "decision": "deny",
                            "reason": f"🛡️ COMMAND SAFETY GATE [HITL REQUIRED]: Subagent '{caller_role or 'worker'}' cannot execute irreversible command ({cmd}). Escalate to root supervisor.",
                        }
                    )
                )
                return
            if requires_hitl:
                hitl_approved = mgr.check_hitl_approval(cmd_hash, session_id=session_id)
            recent_invocations = mgr.get_recent_repeated_invocations(session_id, "run_command", cmd_hash, window_seconds=120.0)
            if not is_diagnostic_command(stripped_cmd) and recent_invocations >= 4:
                mgr.record_tool_invocation(session_id, "run_command", cmd_hash, recorded_tier, "deny")
                print(
                    json.dumps(
                        {
                            "decision": "deny",
                            "reason": f"🛡️ COMMAND SAFETY GATE [CIRCUIT BREAKER]: Command repeatedly executed ({recent_invocations} times in 2m): {cmd}. Aborting loop, request human assistance.",
                        }
                    )
                )
                return
            mgr.record_tool_invocation(
                session_id,
                "run_command",
                cmd_hash,
                "hitl" if (requires_hitl and not hitl_approved) else recorded_tier,
                "allow" if (safe and hitl_approved) else "deny",
            )
        except Exception as err:
            sys.stderr.write(f"[command_safety_gate] State tracking fallback: {err}\n")
            if requires_hitl:
                hitl_approved = False

        if not safe:
            print(json.dumps({"decision": "deny", "reason": reason}))
            return
        if requires_hitl and not hitl_approved:
            print(
                json.dumps(
                    {
                        "decision": "deny",
                        "reason": f"🛡️ COMMAND SAFETY GATE [HITL REQUIRED]: Command has irreversible blast radius ({cmd}). Prompt user via ask_question and record approval before re-executing.",
                    }
                )
            )
            return

        from rtk_task_policy import build_command_overwrite

        overwrite_resp = build_command_overwrite(stripped_cmd, cmd_key, rewritten, is_daemon, args)
        if overwrite_resp:
            print(json.dumps(overwrite_resp))
            return

        print(json.dumps({"decision": "allow"}))
    except Exception as err:
        sys.stderr.write(f"[command_safety_gate] Error: {err}\n")
        print(
            json.dumps(
                {
                    "decision": "deny",
                    "reason": "COMMAND SAFETY GATE: Failed to parse command safely",
                }
            )
        )


if __name__ == "__main__":
    main()
