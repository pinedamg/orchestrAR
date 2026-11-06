#!/usr/bin/env python3
"""Unit tests for subagent_lifecycle_gate.py."""
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

SCRIPTS_DIR = REPO_ROOT / "scripts"
SUBAGENT_LIFECYCLE_GATE = SCRIPTS_DIR / "subagent_lifecycle_gate.py"


class TestSubagentLifecycleGate(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"

    def tearDown(self):
        self.temp_dir.cleanup()

    def set_state(self, state_dict: dict):
        payload = json.dumps(state_dict)
        self.state_file.parent.mkdir(parents=True, exist_ok=True)
        self.state_file.write_text(payload)

    def get_state(self) -> dict:
        if self.state_file.exists() and self.state_file.stat().st_size > 0:
            return json.loads(self.state_file.read_text())
        return {}

    def run_gate(self, flag: str, stdin_data: dict | str) -> dict:
        self.assertTrue(
            SUBAGENT_LIFECYCLE_GATE.exists(),
            f"Target script does not exist: {SUBAGENT_LIFECYCLE_GATE}",
        )
        if isinstance(stdin_data, dict):
            stdin_str = json.dumps(stdin_data)
        else:
            stdin_str = stdin_data

        env = {
            **os.environ,
            "SUBAGENT_STATE_FILE": str(self.state_file),
            "HARNESS_STATE_DB": str(self.tmp_db),
        }
        proc = subprocess.run(
            [sys.executable, str(SUBAGENT_LIFECYCLE_GATE), flag],
            input=stdin_str,
            capture_output=True,
            text=True,
            env=env,
            check=False,
        )
        self.assertEqual(
            proc.returncode,
            0,
            f"Gate command failed with return code {proc.returncode}. Stderr: {proc.stderr}",
        )
        return json.loads(proc.stdout.strip())

    def test_spawn_records_pending_state(self):
        payload = {
            "conversationId": "conv-1",
            "toolCall": {"name": "invoke_subagent"},
        }
        res = self.run_gate("--pre-tool-spawn", payload)
        self.assertEqual(res, {"decision": "allow"})

        state = self.get_state()
        self.assertIn("conv-1", state)
        self.assertTrue(state["conv-1"].get("must_terminate"))

    def test_tool_check_during_pending_state(self):
        self.set_state({
            "conv-1": {
                "must_terminate": True,
                "timestamp": time.time(),
            }
        })
        payload = {
            "conversationId": "conv-1",
            "toolCall": {"name": "view_file"},
        }
        res = self.run_gate("--pre-tool-check", payload)
        self.assertEqual(
            res,
            {
                "decision": "deny",
                "reason": "DETERMINISTIC GATE: Subagent dispatched. Turn must yield to await reactive subagent message.",
            },
        )

    def test_tool_check_different_conv_allowed(self):
        self.set_state({
            "conv-1": {
                "must_terminate": True,
                "timestamp": time.time(),
            }
        })
        payload = {
            "conversationId": "conv-2",
            "toolCall": {"name": "view_file"},
        }
        res = self.run_gate("--pre-tool-check", payload)
        self.assertEqual(res, {"decision": "allow"})

    def test_subagent_finish_clears_lock(self):
        self.set_state({
            "conv-1": {
                "must_terminate": True,
                "timestamp": time.time(),
            }
        })
        payload_finish = {
            "conversationId": "conv-1",
            "toolCall": {"name": "send_message"},
        }
        res_finish = self.run_gate("--subagent-finish", payload_finish)
        self.assertEqual(res_finish, {"decision": "allow"})

        payload_check = {
            "conversationId": "conv-1",
            "toolCall": {"name": "view_file"},
        }
        res_check = self.run_gate("--pre-tool-check", payload_check)
        self.assertEqual(res_check, {"decision": "allow"})

    def test_post_invocation_terminates_and_resets(self):
        self.set_state({
            "conv-1": {
                "must_terminate": True,
                "timestamp": time.time(),
            }
        })
        payload_post = {"conversationId": "conv-1"}
        res_post = self.run_gate("--post-invocation", payload_post)
        self.assertEqual(res_post, {"terminationBehavior": "terminate"})

        # Subsequent post-invocation returns default ({})
        res_subsequent_post = self.run_gate("--post-invocation", payload_post)
        self.assertEqual(res_subsequent_post, {})

        # Subsequent tool check returns allowed
        payload_check = {
            "conversationId": "conv-1",
            "toolCall": {"name": "view_file"},
        }
        res_subsequent_check = self.run_gate("--pre-tool-check", payload_check)
        self.assertEqual(res_subsequent_check, {"decision": "allow"})

    def test_stale_lock_allows(self):
        stale_time = time.time() - 650.0  # >10 min (600s)
        self.set_state({
            "conv-1": {
                "must_terminate": True,
                "timestamp": stale_time,
            }
        })
        payload_check = {
            "conversationId": "conv-1",
            "toolCall": {"name": "view_file"},
        }
        res_check = self.run_gate("--pre-tool-check", payload_check)
        self.assertEqual(res_check, {"decision": "allow"})

        payload_post = {"conversationId": "conv-1"}
        res_post = self.run_gate("--post-invocation", payload_post)
        self.assertEqual(res_post, {})

    def test_reentrant_multi_subagent_dispatch(self):
        # 1. Spawn first subagent
        payload_spawn_1 = {
            "conversationId": "parent-conv",
            "toolCall": {"name": "invoke_subagent", "args": {"Subagents": [{"TypeName": "worker-1"}]}}
        }
        res = self.run_gate("--pre-tool-spawn", payload_spawn_1)
        self.assertEqual(res, {"decision": "allow"})
        state = self.get_state()
        self.assertEqual(state["parent-conv"]["active_count"], 1)
        self.assertTrue(state["parent-conv"]["must_terminate"])

        # 2. Spawn second subagent (reentrant)
        payload_spawn_2 = {
            "conversationId": "parent-conv",
            "toolCall": {"name": "invoke_subagent", "args": {"Subagents": [{"TypeName": "worker-2"}]}}
        }
        res = self.run_gate("--pre-tool-spawn", payload_spawn_2)
        self.assertEqual(res, {"decision": "allow"})
        state = self.get_state()
        self.assertEqual(state["parent-conv"]["active_count"], 2)

        # 3. Post-invocation terminates turn and resets must_terminate
        res_post = self.run_gate("--post-invocation", {"conversationId": "parent-conv"})
        self.assertEqual(res_post, {"terminationBehavior": "terminate"})
        state = self.get_state()
        self.assertFalse(state["parent-conv"]["must_terminate"])
        self.assertEqual(state["parent-conv"]["active_count"], 2)

        # 4. Tool calls blocked while active_count == 2
        payload_check = {"conversationId": "parent-conv", "toolCall": {"name": "view_file"}}
        res_check = self.run_gate("--pre-tool-check", payload_check)
        self.assertEqual(res_check["decision"], "deny")

        # 5. First subagent finishes (Recipient in toolCall args) -> active_count decreases to 1
        finish_1 = {
            "conversationId": "subagent-1",
            "toolCall": {
                "name": "send_message",
                "args": {"Recipient": "parent-conv", "Message": "Task 1 done"}
            }
        }
        res_finish_1 = self.run_gate("--subagent-finish", finish_1)
        self.assertEqual(res_finish_1, {"decision": "allow"})
        state = self.get_state()
        self.assertEqual(state["parent-conv"]["active_count"], 1)

        # 6. Tool calls still blocked while active_count == 1
        res_check_mid = self.run_gate("--pre-tool-check", payload_check)
        self.assertEqual(res_check_mid["decision"], "deny")

        # 7. Second subagent finishes -> active_count decreases to 0, lock cleared
        finish_2 = {
            "conversationId": "subagent-2",
            "toolCall": {
                "name": "send_message",
                "args": {"Recipient": "parent-conv", "Message": "Task 2 done"}
            }
        }
        res_finish_2 = self.run_gate("--subagent-finish", finish_2)
        self.assertEqual(res_finish_2, {"decision": "allow"})
        state = self.get_state()
        self.assertEqual(state["parent-conv"]["active_count"], 0)

        # 8. Tool calls now allowed
        res_check_final = self.run_gate("--pre-tool-check", payload_check)
        self.assertEqual(res_check_final["decision"], "allow")

    def test_multi_subagents_in_single_spawn(self):
        payload_spawn = {
            "conversationId": "parent-multi",
            "toolCall": {
                "name": "invoke_subagent",
                "args": {
                    "Subagents": [
                        {"TypeName": "worker-a"},
                        {"TypeName": "worker-b"}
                    ]
                }
            }
        }
        self.run_gate("--pre-tool-spawn", payload_spawn)
        state = self.get_state()
        self.assertEqual(state["parent-multi"]["active_count"], 2)

        # Finish 1 via sourceMetadata
        finish_1 = {
            "conversationId": "subagent-a",
            "sourceMetadata": {"parentConversationId": "parent-multi"},
            "toolCall": {"name": "send_message", "args": {"Message": "Done A"}}
        }
        self.run_gate("--subagent-finish", finish_1)
        state = self.get_state()
        self.assertEqual(state["parent-multi"]["active_count"], 1)

        # Finish 2 via lowercase recipient in args
        finish_2 = {
            "conversationId": "subagent-b",
            "toolCall": {"name": "send_message", "args": {"recipient": "parent-multi", "message": "Done B"}}
        }
        self.run_gate("--subagent-finish", finish_2)
        state = self.get_state()
        self.assertEqual(state["parent-multi"]["active_count"], 0)

        check_res = self.run_gate("--pre-tool-check", {"conversationId": "parent-multi"})
        self.assertEqual(check_res["decision"], "allow")

    def test_hitl_pause_updates_status_and_approves_pending_cmd(self):
        from scripts.harness_state import HarnessStateManager
        mgr = HarnessStateManager(self.tmp_db)
        mgr.record_tool_invocation("conv-hitl", "run_command", "hash1234567890ab", "hitl", "deny")

        self.set_state({
            "conv-hitl": {
                "status": "pending",
                "active_count": 1,
                "must_terminate": True,
                "timestamp": time.time(),
            }
        })
        res = self.run_gate("--hitl-pause", {"conversationId": "conv-hitl"})
        self.assertEqual(res, {"decision": "allow"})
        state = self.get_state()
        self.assertEqual(state["conv-hitl"]["status"], "waiting_hitl")
        self.assertTrue(mgr.check_hitl_approval("hash1234567890ab"))

    def test_subagent_hitl_pause_denied_and_instructs_escalation(self):
        payload = {
            "conversationId": "subagent-123",
            "callerRole": "requirements-analyst",
            "sourceMetadata": {"parentConversationId": "parent-456"}
        }
        res = self.run_gate("--hitl-pause", payload)
        self.assertEqual(res["decision"], "deny")
        self.assertIn("HARNESS SUBAGENT HITL GATE", res["reason"])
        self.assertIn("escalation_required", res["reason"])

    def test_subagent_escalation_message_does_not_terminate_parent(self):
        self.set_state({
            "parent-conv": {
                "role": "requirements-analyst",
                "status": "pending",
                "active_count": 1,
                "must_terminate": True,
                "timestamp": time.time(),
            }
        })
        escalation_payload = {
            "conversationId": "sub-conv",
            "subagentRole": "requirements-analyst",
            "sourceMetadata": {"parentConversationId": "parent-conv"},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": "parent-conv",
                    "Message": json.dumps({
                        "status": "escalation_required",
                        "question": "Choose CLI style",
                        "options": ["A", "B"]
                    })
                }
            }
        }
        res = self.run_gate("--subagent-finish", escalation_payload)
        self.assertEqual(res["decision"], "allow")
        state = self.get_state()
        self.assertEqual(state["parent-conv"]["status"], "waiting_hitl")
        self.assertFalse(state["parent-conv"]["must_terminate"])
        self.assertEqual(state["parent-conv"]["active_count"], 1)

    def test_parent_to_subagent_message_allowed_and_resumes_pending(self):
        self.set_state({
            "parent-conv": {
                "role": "modular-coder",
                "status": "waiting_hitl",
                "active_count": 1,
                "must_terminate": False,
                "timestamp": time.time(),
            }
        })
        parent_reply_payload = {
            "conversationId": "parent-conv",
            "callerRole": "orchestrar",
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": "sub-worker-456",
                    "Message": json.dumps({"choice": "Option A approved"})
                }
            }
        }
        res = self.run_gate("--subagent-finish", parent_reply_payload)
        self.assertEqual(res["decision"], "allow")
        state = self.get_state()
        self.assertEqual(state["parent-conv"]["status"], "pending")
        self.assertTrue(state["parent-conv"]["must_terminate"])


    def test_direct_compound_tool_call_rejected(self):
        payload_colon = {
            "conversationId": "conv-colon",
            "toolCall": {"name": "brave-search:brave_web_search"}
        }
        res_colon = self.run_gate("--pre-tool-check", payload_colon)
        self.assertEqual(res_colon["decision"], "deny")
        self.assertIn("DETERMINISTIC MCP GATE: Direct compound tool call", res_colon["reason"])

        payload_slash = {
            "conversationId": "conv-slash",
            "toolCall": {"name": "context7/resolve-library-id"}
        }
        res_slash = self.run_gate("--pre-tool-check", payload_slash)
        self.assertEqual(res_slash["decision"], "deny")
        self.assertIn("DETERMINISTIC MCP GATE: Direct compound tool call", res_slash["reason"])


if __name__ == '__main__':
    unittest.main()
