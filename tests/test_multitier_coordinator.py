"""End-to-end multi-tier agent coordination simulation test (2026 Edition)."""
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"


def run_script(script_name: str, args: list, input_data: dict, env: dict = None) -> tuple[int, dict, str]:
    target = SCRIPTS_DIR / script_name
    merged_env = os.environ.copy()
    if env:
        merged_env.update(env)

    proc = subprocess.run(
        [sys.executable, str(target)] + args,
        input=json.dumps(input_data) if input_data is not None else "",
        text=True,
        capture_output=True,
        env=merged_env,
        check=False,
    )
    stdout_trimmed = proc.stdout.strip()
    data = json.loads(stdout_trimmed) if stdout_trimmed else {}
    return proc.returncode, data, proc.stderr


class TestMultitierCoordinator(unittest.TestCase):
    def setUp(self):
        self.tmp_lock = tempfile.NamedTemporaryFile(suffix=".json", delete=False)
        self.tmp_lock.close()
        self.tmp_db = tempfile.NamedTemporaryFile(suffix=".db", delete=False)
        self.tmp_db.close()
        self.env = {
            "SUBAGENT_STATE_FILE": self.tmp_lock.name,
            "HARNESS_STATE_DB": self.tmp_db.name
        }

    def tearDown(self):
        Path(self.tmp_lock.name).unlink(missing_ok=True)
        Path(self.tmp_db.name).unlink(missing_ok=True)

    def test_end_to_end_multitier_coordinated_flow(self):
        root_conv = "root-orchestrar-orch"
        arch_conv = "sub-tech-arch-101"
        schema_conv = "leaf-schema-des-202"

        # 1. Root (orchestrar) spawns Level-1 tech-architect
        spawn_arch = {
            "conversationId": root_conv,
            "callerRole": "orchestrar",
            "toolCall": {
                "name": "invoke_subagent",
                "args": {"TypeName": "tech-architect", "Role": "Architect", "Prompt": "Formulate DBML schemas and contracts for auth service"},
            },
        }
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--pre-tool-spawn"], spawn_arch, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # Root turn yields: post-invocation terminates turn to await subagent
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--post-invocation"], {"conversationId": root_conv}, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("terminationBehavior"), "terminate")

        # 2. Subagent (tech-architect) attempts direct ask_question -> blocked by gate
        subagent_ask = {
            "conversationId": arch_conv,
            "callerRole": "tech-architect",
            "sourceMetadata": {"parentConversationId": root_conv},
            "toolCall": {"name": "ask_question", "args": {"question": "Choose SQL vs NoSQL"}},
        }
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--hitl-pause"], subagent_ask, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "deny")
        self.assertIn("HARNESS SUBAGENT HITL GATE", out.get("reason", ""))

        # 3. Subagent escalates to parent via send_message
        escalation_msg = json.dumps({
            "status": "escalation_required",
            "question": "Choose database engine",
            "options": ["PostgreSQL", "SQLite"]
        })
        escalation_payload = {
            "conversationId": arch_conv,
            "callerRole": "tech-architect",
            "sourceMetadata": {"parentConversationId": root_conv},
            "toolCall": {"name": "send_message", "args": {"Recipient": root_conv, "Message": escalation_msg}},
        }
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--subagent-finish"], escalation_payload, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 4. Root receives escalation, calls ask_question interactively
        root_ask = {"conversationId": root_conv, "callerRole": "orchestrar", "toolCall": {"name": "ask_question"}}
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--hitl-pause"], root_ask, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # Post-invocation does NOT terminate when waiting for human input
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--post-invocation"], {"conversationId": root_conv}, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("terminationBehavior", ""), "")

        # 5. Root delivers user choice down to tech-architect
        relay_payload = {
            "conversationId": root_conv,
            "callerRole": "orchestrar",
            "toolCall": {"name": "send_message", "args": {"Recipient": arch_conv, "Message": json.dumps({"decision": "PostgreSQL"})}},
        }
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--subagent-finish"], relay_payload, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 6. Tech-architect spawns Level-2 schema-designer
        spawn_schema = {
            "conversationId": arch_conv,
            "callerRole": "tech-architect",
            "sourceMetadata": {"parentConversationId": root_conv},
            "toolCall": {
                "name": "invoke_subagent",
                "args": {"TypeName": "schema-designer", "Role": "Designer", "Prompt": "Generate PostgreSQL DBML schema under docs/"},
            },
        }
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--pre-tool-spawn"], spawn_schema, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 7. Schema-designer writes valid schema under docs/
        write_schema_payload = {
            "callerRole": "schema-designer",
            "sourceMetadata": {"parentConversationId": arch_conv},
            "toolCall": {
                "name": "write_to_file",
                "args": {"TargetFile": "docs/schema.dbml", "CodeContent": "Table users { id int [pk] }\n"},
            },
        }
        c, out, _ = run_script("gate_runner.py", ["--pre"], write_schema_payload, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 8. Schema-designer completes and delivers structured payload to tech-architect
        schema_finish_msg = json.dumps({
            "contract_files": ["docs/schema.dbml"],
            "data_models": ["User"],
            "dbml_files": ["docs/schema.dbml"],
            "mermaid_diagram_paths": ["docs/architecture.md"]
        })
        schema_finish_payload = {
            "conversationId": schema_conv,
            "subagentRole": "schema-designer",
            "sourceMetadata": {"parentConversationId": arch_conv},
            "toolCall": {"name": "send_message", "args": {"Recipient": arch_conv, "Message": schema_finish_msg}},
        }
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--subagent-finish"], schema_finish_payload, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 9. Tech-architect delivers final architecture report up to orchestrar
        arch_finish_msg = json.dumps({
            "status": "completed",
            "architecture_plan": "PostgreSQL unified relational schema",
            "contract_files": ["docs/schema.dbml"],
            "risk_mitigations": ["Read replicas for high traffic"]
        })
        arch_finish_payload = {
            "conversationId": arch_conv,
            "subagentRole": "tech-architect",
            "sourceMetadata": {"parentConversationId": root_conv},
            "toolCall": {"name": "send_message", "args": {"Recipient": root_conv, "Message": arch_finish_msg}},
        }
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--subagent-finish"], arch_finish_payload, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")

        # 10. Root orchestrar has all locks released; next tool call allowed
        c, out, _ = run_script("subagent_lifecycle_gate.py", ["--pre-tool-check"], {"conversationId": root_conv}, self.env)
        self.assertEqual(c, 0)
        self.assertEqual(out.get("decision"), "allow")


if __name__ == "__main__":
    unittest.main()
