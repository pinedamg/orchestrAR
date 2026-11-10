#!/usr/bin/env python3
"""Manage Subagents CLI - Subagent Lifecycle and HITL State Inspection Utility."""

import argparse
import json
import os
import sys
import time
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from harness_state import HarnessStateManager
from hitl_state import HITLStateManager


def get_subagents_list(
    hitl_mgr: HITLStateManager, harness_mgr: HarnessStateManager
) -> list[dict]:
    conn = hitl_mgr.get_connection()
    try:
        rows = conn.execute(
            "SELECT conversation_id, role, parent_id, status, timestamp, expires_at, metadata_json "
            "FROM subagent_locks ORDER BY timestamp DESC;"
        ).fetchall()
        return [dict(r) for r in rows]
    finally:
        conn.close()


def unblock_subagent(hitl_mgr: HITLStateManager, conv_id: str) -> bool:
    now = time.time()
    conn = hitl_mgr.get_connection()
    try:
        with conn:
            c = conn.execute(
                "UPDATE subagent_locks SET status = 'running', timestamp = ? WHERE conversation_id = ?;",
                (now, conv_id),
            ).rowcount
            conn.execute(
                "UPDATE agent_spans SET status = 'running', updated_at = ? WHERE span_id = ? OR span_id LIKE ?;",
                (now, conv_id, f"{conv_id}:%"),
            )
            return c > 0
    finally:
        conn.close()


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Manage Subagent Lifecycle & HITL States"
    )
    parser.add_argument(
        "--list", action="store_true", help="List active and blocked subagents"
    )
    parser.add_argument("--json", action="store_true", help="Format output as JSON")
    parser.add_argument(
        "--abort", type=str, metavar="CONV_ID", help="Abort subagent by conversation ID"
    )
    parser.add_argument(
        "--kill-blocked",
        action="store_true",
        help="Batch abort all hitl_blocked subagents",
    )
    parser.add_argument(
        "--unblock", type=str, metavar="CONV_ID", help="Unblock a hitl_blocked subagent"
    )
    args = parser.parse_args()

    db_path = os.environ.get("HARNESS_STATE_DB")
    hitl_mgr = HITLStateManager(db_path=db_path)
    harness_mgr = HarnessStateManager(db_path=db_path)

    if args.list:
        subagents = get_subagents_list(hitl_mgr, harness_mgr)
        if args.json:
            print(json.dumps(subagents, indent=2))
        else:
            if not subagents:
                print("No subagents registered.")
            else:
                for s in subagents:
                    print(
                        f"[{s['status'].upper()}] {s['conversation_id']} ({s['role']})"
                    )
    elif args.abort:
        ok = hitl_mgr.abort_subagent(args.abort)
        res = {
            "status": "aborted" if ok else "not_found",
            "conversation_id": args.abort,
        }
        print(json.dumps(res) if args.json else f"Aborted {args.abort}: {ok}")
    elif args.kill_blocked:
        killed = hitl_mgr.kill_blocked()
        res = {"status": "killed", "killed_count": len(killed), "conversations": killed}
        print(
            json.dumps(res)
            if args.json
            else f"Killed {len(killed)} blocked subagent(s)."
        )
    elif args.unblock:
        ok = unblock_subagent(hitl_mgr, args.unblock)
        res = {
            "status": "unblocked" if ok else "not_found",
            "conversation_id": args.unblock,
        }
        print(json.dumps(res) if args.json else f"Unblocked {args.unblock}: {ok}")
    else:
        parser.print_help()


if __name__ == "__main__":
    main()
