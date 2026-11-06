#!/usr/bin/env python3
"""
Deterministic Demo Telemetry Seeder for orchestrAR Live Control Panel.
Populates multi-tier agent spans, active locks, allowed/denied tool invocations,
and circuit-breaker events into ephemeral or specified SQLite databases.
"""
import json
import sys
import time
from pathlib import Path
from typing import Any, Dict, Optional

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from harness_state import HarnessStateManager
from telemetry_manager import HarnessTelemetryManager, emit_telemetry


def seed_demo_telemetry(
    state_db_path: Optional[Path | str] = None,
    telemetry_db_path: Optional[Path | str] = None,
) -> Dict[str, Any]:
    """Seeds realistic multi-tier orchestrAR execution traces and safety gate events."""
    state_mgr = HarnessStateManager(Path(state_db_path) if state_db_path else None)
    tel_mgr = HarnessTelemetryManager(Path(telemetry_db_path) if telemetry_db_path else None)
    session_id = "demo-orchestrar-session-01"
    now = time.time()

    spans = [
        ("span-demo-01", session_id, "user", "orchestrar", "running",
         "Orchestrate zero-trust multi-agent pipeline and enforce safety gates",
         "Delegating architecture alignment and TDD implementation waves...", 1420, 1850.0),
        ("span-demo-02", session_id, "orchestrar", "tech-architect", "completed",
         "Design unified SQLite WAL state and telemetry schema",
         "Approved DBML specification and modular boundaries (<400 lines).", 980, 640.0),
        ("span-demo-03", session_id, "tech-architect", "schema-designer", "completed",
         "Compile docs/schemas/harness_state.dbml to deterministic SQL DDL",
         "Generated idempotent DDL with unified hitl_approvals table.", 610, 320.0),
        ("span-demo-04", session_id, "orchestrar", "code-engineer", "running",
         "Execute Red-Green-Refactor cycle for telemetry demo seed and gates",
         "Coordinating test-builder and modular-coder subagents...", 1150, 920.0),
        ("span-demo-05", session_id, "code-engineer", "test-builder", "completed",
         "Create deterministic unit tests for OSS release polish",
         "RED state verified across 4 test cases in test_oss_release_polish.py.", 740, 410.0),
        ("span-demo-06", session_id, "code-engineer", "modular-coder", "running",
         "Implement minimal cohesive code to turn failing tests GREEN",
         "Applying schema unification and seeding telemetry state...", 890, 530.0),
    ]
    for span_id, sid, p_role, a_role, st, prompt_p, resp_p, tokens, dur in spans:
        state_mgr.record_agent_span(span_id, sid, p_role, a_role, st, prompt_p, resp_p, tokens, dur)

    state_mgr.set_subagent_lock(
        conversation_id=session_id,
        role="code-engineer",
        parent_id="orchestrar",
        ttl_seconds=600.0,
        metadata={
            "status": "running",
            "active_subagents": ["modular-coder"],
            "spawned_roles": ["tech-architect", "code-engineer"],
        },
    )

    invocations = [
        (session_id, "view_file", "harness_state.py", "read_only", "allow"),
        (session_id, "write_to_file", "telemetry_demo", "write", "allow"),
        (session_id, "run_command", "pytest_unittest", "test", "allow"),
        (session_id, "run_command", "rm -rf /", "critical", "deny"),
    ]
    for sid, tool_name, args_hash, risk_tier, decision in invocations:
        state_mgr.record_tool_invocation(sid, tool_name, args_hash, risk_tier, decision)

    with tel_mgr.get_connection() as conn:
        conn.execute(
            """
            INSERT OR REPLACE INTO circuit_breaker_events (
                event_id, session_id, breaker_type, signature,
                trigger_count, window_seconds, action_taken, created_at, normalized_hash
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);
            """,
            ("cb-demo-01", session_id, "identical_command_loop", "run_command:rm -rf /",
             3, 300.0, "deny_and_escalate", now, "deadbeefcafebabe"),
        )

    emit_telemetry("demo_telemetry_seeded", {"session_id": session_id}, status="ok")
    return state_mgr.get_live_dashboard_state()


if __name__ == "__main__":
    state = seed_demo_telemetry()
    print(json.dumps({"status": "seeded", "spans": len(state.get("recent_spans", []))}))
