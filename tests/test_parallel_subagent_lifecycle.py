"""Unit and integration tests for parallel subagent lifecycle and cross-platform fallbacks.

Tests:
1. test_parallel_subagents_completion_role_matching:
   Validates that when multiple subagents are spawned in parallel, completion
   payload contract validation accurately matches the actual completing subagent
   instead of defaulting to the last-spawned role.
2. test_lazy_harness_state_manager_init:
   Verifies scripts.subagent_lifecycle_gate exposes a lazy getter / dynamic resolution
   for HarnessStateManager, respecting HARNESS_STATE_DB configured after module import.
3. test_chrome_unlock_posix_fallback:
   Verifies scripts.chrome_unlock falls back to `ps -o ppid= -p <pid>` when /proc is absent.
"""

import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

REPO_ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(REPO_ROOT))
SUBAGENT_LIFECYCLE_GATE = REPO_ROOT / "scripts" / "subagent_lifecycle_gate.py"


class TestParallelSubagentLifecycle(unittest.TestCase):
    """Lifecycle tests for parallel subagents and runtime environment gates."""

    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.state_file = Path(self.temp_dir.name) / "pending_subagents.json"
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"

    def tearDown(self):
        self.temp_dir.cleanup()

    def run_gate(self, flag: str, stdin_data: dict | str, env_overrides: dict | None = None) -> dict:
        self.assertTrue(
            SUBAGENT_LIFECYCLE_GATE.exists(),
            f"Target script does not exist: {SUBAGENT_LIFECYCLE_GATE}",
        )
        stdin_str = json.dumps(stdin_data) if isinstance(stdin_data, dict) else stdin_data
        env = {
            **os.environ,
            "SUBAGENT_STATE_FILE": str(self.state_file),
            "HARNESS_STATE_DB": str(self.tmp_db),
        }
        if env_overrides:
            env.update(env_overrides)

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
            f"Gate command failed with code {proc.returncode}. Stderr: {proc.stderr}",
        )
        return json.loads(proc.stdout.strip())

    def test_parallel_subagents_completion_role_matching(self):
        """Test role attribution when parallel subagents complete in sequence.

        When two subagents (e.g. test-builder and schema-designer) are spawned in parallel,
        completing the first subagent must validate against the first subagent schema,
        not against the last-spawned role schema.
        """
        conv_id = "parent-parallel-session"
        spawn_payload = {
            "conversationId": conv_id,
            "toolCall": {
                "name": "invoke_subagent",
                "args": {
                    "Subagents": [
                        {
                            "TypeName": "test-builder",
                            "Prompt": "Implement targeted unit tests validating subagent role contracts.",
                        },
                        {
                            "TypeName": "schema-designer",
                            "Prompt": "Design data models and contracts for parallel lifecycle state tracking.",
                        },
                    ]
                },
            },
        }

        # 1. Spawn both subagents in parallel
        spawn_res = self.run_gate("--pre-tool-spawn", spawn_payload)
        self.assertEqual(spawn_res.get("decision"), "allow", f"Spawn rejected: {spawn_res}")

        with open(self.state_file, "r") as f:
            state_after_spawn = json.load(f)
        parent_entry = state_after_spawn.get(conv_id, {})
        self.assertEqual(parent_entry.get("active_count"), 2)
        self.assertIn("test-builder", parent_entry.get("roles", []))
        self.assertIn("schema-designer", parent_entry.get("roles", []))

        # 2. First subagent (test-builder) completes with test-builder schema
        tb_payload = {
            "test_file": "tests/test_parallel_subagent_lifecycle.py",
            "test_status": "RED",
            "expected_failure_reason": "Role mismatch on parallel completion",
        }
        finish_tb = {
            "conversationId": "subagent-tb-001",
            "sourceMetadata": {"parentConversationId": conv_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": conv_id,
                    "Message": json.dumps(tb_payload),
                },
            },
        }

        finish_tb_res = self.run_gate("--subagent-finish", finish_tb)
        self.assertEqual(
            finish_tb_res.get("decision"),
            "allow",
            f"First subagent completion failed; falsely checked against last role? {finish_tb_res.get('reason')}",
        )

        with open(self.state_file, "r") as f:
            state_mid = json.load(f)
        mid_entry = state_mid.get(conv_id, {})
        self.assertEqual(mid_entry.get("active_count"), 1)

        # 3. Second subagent (schema-designer) completes with schema-designer schema
        sd_payload = {
            "contract_files": ["contracts/subagent_contract.json"],
            "data_models": ["SubagentRoleRecord"],
            "dbml_files": ["docs/subagent_schema.dbml"],
            "mermaid_diagram_paths": ["docs/subagent_sequence.mmd"],
        }
        finish_sd = {
            "conversationId": "subagent-sd-002",
            "sourceMetadata": {"parentConversationId": conv_id},
            "toolCall": {
                "name": "send_message",
                "args": {
                    "Recipient": conv_id,
                    "Message": json.dumps(sd_payload),
                },
            },
        }

        finish_sd_res = self.run_gate("--subagent-finish", finish_sd)
        self.assertEqual(
            finish_sd_res.get("decision"),
            "allow",
            f"Second subagent completion failed: {finish_sd_res.get('reason')}",
        )

        with open(self.state_file, "r") as f:
            state_final = json.load(f)
        final_entry = state_final.get(conv_id, {})
        self.assertEqual(final_entry.get("active_count"), 0)
        self.assertFalse(final_entry.get("must_terminate", True))

    def test_lazy_harness_state_manager_init(self):
        """Verify scripts.subagent_lifecycle_gate supports lazy/dynamic state manager initialization.

        Importing subagent_lifecycle_gate must expose get_state_manager() so that setting
        HARNESS_STATE_DB after module import redirects database operations to the configured path
        instead of permanently caching the default path (~/.agents/run/harness.db).
        """
        from scripts import subagent_lifecycle_gate

        self.assertTrue(
            hasattr(subagent_lifecycle_gate, "get_state_manager"),
            "scripts.subagent_lifecycle_gate must expose a get_state_manager() lazy getter",
        )

        custom_db_path = str(Path(self.temp_dir.name) / "custom_lazy_test.db")
        orig_env = os.environ.get("HARNESS_STATE_DB")
        try:
            os.environ["HARNESS_STATE_DB"] = custom_db_path
            mgr = subagent_lifecycle_gate.get_state_manager()
            self.assertIsNotNone(mgr, "get_state_manager() must return a HarnessStateManager instance")
            mgr_path = str(getattr(mgr, "db_path", ""))
            self.assertEqual(
                mgr_path,
                custom_db_path,
                f"get_state_manager() did not respect updated HARNESS_STATE_DB: got {mgr_path}",
            )
        finally:
            if orig_env is not None:
                os.environ["HARNESS_STATE_DB"] = orig_env
            else:
                os.environ.pop("HARNESS_STATE_DB", None)

    def test_chrome_unlock_posix_fallback(self):
        """Verify chrome_unlock.get_process_ppid falls back to `ps -o ppid= -p <pid>` when /proc is absent."""
        from scripts import chrome_unlock

        target_pid = 76543
        expected_ppid = 12345
        ps_output = f"  {expected_ppid}\n"

        def mock_open_proc(file, *args, **kwargs):
            if str(file).startswith("/proc"):
                raise FileNotFoundError(f"[Errno 2] No such file or directory: {file}")
            return orig_open(file, *args, **kwargs)

        orig_open = open

        def mock_subprocess_runner(*args, **kwargs):
            cmd = args[0] if args else kwargs.get("args", [])
            cmd_str = " ".join(cmd) if isinstance(cmd, list) else str(cmd)
            if "ps" in cmd_str and str(target_pid) in cmd_str:
                mock_proc = MagicMock()
                mock_proc.returncode = 0
                mock_proc.stdout = ps_output
                return mock_proc
            mock_proc = MagicMock()
            mock_proc.returncode = 1
            mock_proc.stdout = ""
            return mock_proc

        with patch("builtins.open", side_effect=mock_open_proc), \
             patch("subprocess.run", side_effect=mock_subprocess_runner) as mock_run, \
             patch("subprocess.check_output", return_value=ps_output) as mock_check_output:

            resolved_ppid = chrome_unlock.get_process_ppid(target_pid)

            self.assertEqual(
                resolved_ppid,
                expected_ppid,
                f"get_process_ppid should resolve {expected_ppid} via ps fallback when /proc is absent, got {resolved_ppid}",
            )
            fallback_invoked = mock_run.called or mock_check_output.called
            self.assertTrue(
                fallback_invoked,
                "Expected chrome_unlock.get_process_ppid to invoke ps fallback via subprocess",
            )


if __name__ == "__main__":
    unittest.main()
