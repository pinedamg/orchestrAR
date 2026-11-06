#!/usr/bin/env python3
"""Tests for Arize Phoenix & OpenInference Telemetry Exporter Bridge (TDD RED)."""
import os, shutil, sqlite3, sys, tempfile, unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.append(str(SCRIPTS_DIR))

from telemetry_manager import HarnessTelemetryManager

try:
    from phoenix_exporter import (
        PhoenixExporter,
        drain_telemetry,
        export_spans_to_otlp,
        map_auto_healing_event_attributes,
        map_tool_execution_to_openinference_span,
    )
except ImportError:
    try:
        from scripts.phoenix_exporter import (
            PhoenixExporter,
            drain_telemetry,
            export_spans_to_otlp,
            map_auto_healing_event_attributes,
            map_tool_execution_to_openinference_span,
        )
    except ImportError:
        PhoenixExporter = None
        drain_telemetry = None
        export_spans_to_otlp = None
        map_auto_healing_event_attributes = None
        map_tool_execution_to_openinference_span = None


class TestPhoenixExporter(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.db_path = Path(self.temp_dir) / "harness_telemetry.db"
        self.watermark_file = Path(self.temp_dir) / "phoenix_watermark.json"
        self.manager = HarnessTelemetryManager(db_path=self.db_path)

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def _insert_execution(self, conn, exec_id: str, ts: float, status="ok", err=None, dur=50.0):
        conn.execute(
            """INSERT INTO tool_executions (execution_id, session_id, tool_name, args_hash,
               args_preview, status, exit_code, duration_ms, error_type, error_message, created_at)
               VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)""",
            (exec_id, "sess-alpha", "run_command", f"h_{exec_id}", '{"cmd": "pytest"}',
             status, 0 if status == "ok" else 1, dur, "Error" if status != "ok" else None, err, ts),
        )

    def test_map_tool_execution_to_openinference_span(self):
        self.assertIsNotNone(
            map_tool_execution_to_openinference_span,
            "scripts.phoenix_exporter.map_tool_execution_to_openinference_span not implemented",
        )
        error_row = {
            "execution_id": "exec-err-1", "session_id": "sess-alpha", "tool_name": "run_command",
            "args_hash": "hash123", "args_preview": '{"CommandLine": "pytest tests/foo.py"}',
            "status": "error", "exit_code": 1, "duration_ms": 1420.0,
            "error_type": "ProcessError", "error_message": "Command returned exit code 1",
            "created_at": 1730000000.0,
        }
        span = map_tool_execution_to_openinference_span(error_row)
        self.assertIsInstance(span, dict)
        attrs = span.get("attributes", {})
        self.assertEqual(attrs.get("openinference.span.kind"), "TOOL")
        self.assertEqual(attrs.get("tool.name"), "run_command")
        self.assertEqual(attrs.get("session.id"), "sess-alpha")
        self.assertEqual(attrs.get("error.message"), "Command returned exit code 1")
        self.assertEqual(attrs.get("status.code", "ERROR"), "ERROR")
        self.assertIn("pytest", str(attrs.get("tool.parameters") or attrs.get("input.value")))

        ok_row = {
            "execution_id": "exec-ok-2", "session_id": "sess-alpha", "tool_name": "view_file",
            "args_hash": "hash456", "args_preview": '{"AbsolutePath": "/tmp/test.py"}',
            "status": "ok", "exit_code": 0, "duration_ms": 15.2,
            "error_type": None, "error_message": None, "created_at": 1730000010.0,
        }
        ok_span = map_tool_execution_to_openinference_span(ok_row)
        ok_attrs = ok_span.get("attributes", {})
        self.assertEqual(ok_attrs.get("openinference.span.kind"), "TOOL")
        self.assertEqual(ok_attrs.get("tool.name"), "view_file")
        self.assertNotIn("error.message", ok_attrs)
        self.assertEqual(ok_attrs.get("status.code", "OK"), "OK")

    def test_map_auto_healing_event_attributes(self):
        self.assertIsNotNone(
            map_auto_healing_event_attributes,
            "scripts.phoenix_exporter.map_auto_healing_event_attributes not implemented",
        )
        t1 = {
            "tier": "tier1_transparent", "status": "healed",
            "signature": "SyntaxError: invalid syntax", "remediation": "applied autofix rule",
        }
        a1 = map_auto_healing_event_attributes(t1)
        self.assertEqual(a1.get("healing.tier"), "tier1_transparent")
        self.assertEqual(a1.get("healing.status"), "healed")
        self.assertEqual(a1.get("error.signature"), "SyntaxError: invalid syntax")
        self.assertEqual(a1.get("remediation_hint"), "applied autofix rule")

        t2 = {
            "tier": "tier2_diagnostic", "status": "repaired",
            "signature": "ModuleNotFoundError: foo", "remediation": "suggested pip install foo",
        }
        a2 = map_auto_healing_event_attributes(t2)
        self.assertEqual(a2.get("healing.tier"), "tier2_diagnostic")
        self.assertEqual(a2.get("healing.status"), "repaired")

        unres = {
            "tier": "tier2_diagnostic", "status": "unresolved",
            "signature": "MemoryError: OOM", "remediation": "manual intervention required",
        }
        a3 = map_auto_healing_event_attributes(unres)
        self.assertEqual(a3.get("healing.status"), "unresolved")

        with self.assertRaises(ValueError):
            map_auto_healing_event_attributes({"tier": "tier9_unknown", "status": "healed"})
        with self.assertRaises(ValueError):
            map_auto_healing_event_attributes({"tier": "tier1_transparent", "status": "bad_status"})

    def test_phoenix_sync_state_watermark(self):
        self.assertIsNotNone(
            PhoenixExporter,
            "scripts.phoenix_exporter.PhoenixExporter not implemented",
        )
        exporter = PhoenixExporter(
            db_path=self.db_path, watermark_path=self.watermark_file, endpoint="http://localhost:6006/v1/traces",
        )
        self.assertEqual(exporter.get_watermark(), 0.0)

        conn = self.manager.get_connection()
        self._insert_execution(conn, "ex-1", ts=100.0)
        self._insert_execution(conn, "ex-2", ts=200.0)
        conn.close()

        with patch.object(exporter, "export_spans", return_value=True):
            processed_first = exporter.drain_telemetry()
            self.assertEqual(processed_first, 2)
            self.assertEqual(exporter.get_watermark(), 200.0)

            processed_dup = exporter.drain_telemetry()
            self.assertEqual(processed_dup, 0)
            self.assertEqual(exporter.get_watermark(), 200.0)

            conn = self.manager.get_connection()
            self._insert_execution(conn, "ex-3", ts=300.0)
            conn.close()

            processed_new = exporter.drain_telemetry()
            self.assertEqual(processed_new, 1)
            self.assertEqual(exporter.get_watermark(), 300.0)

        reloaded = PhoenixExporter(
            db_path=self.db_path, watermark_path=self.watermark_file, endpoint="http://localhost:6006/v1/traces",
        )
        self.assertEqual(reloaded.get_watermark(), 300.0)

    def test_drain_telemetry_batch_empty_and_records(self):
        self.assertIsNotNone(
            drain_telemetry,
            "scripts.phoenix_exporter.drain_telemetry not implemented",
        )
        with patch("urllib.request.urlopen"):
            empty_count = drain_telemetry(
                db_path=self.db_path, watermark_path=self.watermark_file, endpoint="http://localhost:6006/v1/traces",
            )
            self.assertEqual(empty_count, 0)

            conn = self.manager.get_connection()
            for i in range(1, 6):
                self._insert_execution(conn, f"batch-ex-{i}", ts=100.0 + i)
            conn.close()

            batched_count = drain_telemetry(
                db_path=self.db_path, watermark_path=self.watermark_file,
                endpoint="http://localhost:6006/v1/traces", batch_size=2,
            )
            self.assertEqual(batched_count, 5)

    def test_resilience_when_phoenix_offline(self):
        self.assertIsNotNone(
            PhoenixExporter,
            "scripts.phoenix_exporter.PhoenixExporter not implemented",
        )
        offline_endpoint = "http://127.0.0.1:59999/v1/traces"
        exporter = PhoenixExporter(
            db_path=self.db_path, watermark_path=self.watermark_file, endpoint=offline_endpoint,
        )

        conn = self.manager.get_connection()
        self._insert_execution(conn, "offline-ex-1", ts=500.0)
        conn.close()

        processed = exporter.drain_telemetry()
        self.assertEqual(processed, 0)
        self.assertEqual(exporter.get_watermark(), 0.0)

        conn = self.manager.get_connection()
        self._insert_execution(conn, "offline-ex-2", ts=600.0)
        rows = conn.execute("SELECT count(*) FROM tool_executions;").fetchone()[0]
        self.assertEqual(rows, 2)
        integrity = conn.execute("PRAGMA integrity_check;").fetchone()[0]
        self.assertEqual(integrity.lower(), "ok")
        conn.close()

    def test_export_spans_to_otlp_project_headers_and_resource_attributes(self):
        self.assertIsNotNone(export_spans_to_otlp)
        dummy_span = {"name": "test_tool", "attributes": {"foo": "bar"}}
        with patch("urllib.request.urlopen") as mock_urlopen, patch("urllib.request.Request") as mock_request:
            mock_resp = MagicMock()
            mock_resp.status = 200
            mock_urlopen.return_value.__enter__.return_value = mock_resp

            res = export_spans_to_otlp([dummy_span], endpoint="http://localhost:6006/v1/traces")
            self.assertTrue(res)
            self.assertTrue(mock_request.called)

            args, kwargs = mock_request.call_args
            headers = kwargs.get("headers", {})
            self.assertEqual(headers.get("x-project-name"), "orchestrar")
            self.assertEqual(headers.get("Content-Type"), "application/json")

            import json
            payload = json.loads(kwargs.get("data", b"{}").decode("utf-8"))
            resource_attrs = payload["resourceSpans"][0]["resource"]["attributes"]
            attr_map = {item["key"]: item["value"]["stringValue"] for item in resource_attrs}
            self.assertEqual(attr_map.get("openinference.project.name"), "orchestrar")
            self.assertEqual(attr_map.get("service.name"), "orchestrar")

    def test_trace_and_span_canonical_hex_format(self):
        row = {
            "execution_id": "exec-abc-123",
            "session_id": "sess-alpha-uuid-456",
            "tool_name": "run_command",
            "status": "ok",
            "created_at": 1730000000.0,
            "duration_ms": 100.0,
        }
        span = map_tool_execution_to_openinference_span(row)
        self.assertEqual(len(span["traceId"]), 32)
        self.assertTrue(all(c in "0123456789abcdef" for c in span["traceId"]))
        self.assertEqual(len(span["spanId"]), 16)
        self.assertTrue(all(c in "0123456789abcdef" for c in span["spanId"]))
        self.assertEqual(span["name"], "Tool: run_command")

    def test_ui_readable_names_and_enriched_openinference_attributes(self):
        # 1. Tool execution naming and attributes (OK and FAILED)
        tool_row = {
            "execution_id": "tool-1", "session_id": "sess-1",
            "tool_name": "run_command", "args_preview": "pytest tests/foo.py",
            "status": "ok", "duration_ms": 50.0, "agent_role": "executor",
        }
        tool_span = map_tool_execution_to_openinference_span(tool_row)
        self.assertEqual(tool_span["name"], "Tool: run_command")
        attrs = tool_span["attributes"]
        self.assertEqual(attrs.get("openinference.span.kind"), "TOOL")
        self.assertEqual(attrs.get("agent.name"), "executor")
        self.assertEqual(attrs.get("agent_role"), "executor")
        self.assertEqual(attrs.get("input.value"), "pytest tests/foo.py")
        self.assertEqual(attrs.get("output.value"), "ok")

        fail_row = {
            "execution_id": "tool-fail", "session_id": "sess-1",
            "tool_name": "run_command", "status": "error", "error_message": "Command failed with code 1",
        }
        fail_span = map_tool_execution_to_openinference_span(fail_row)
        self.assertEqual(fail_span["name"], "Tool: run_command [FAILED]")
        self.assertEqual(fail_span["attributes"].get("error.summary"), "Command failed with code 1")

        # 2. Auto-healing span naming and attributes
        heal_row = {
            "execution_id": "heal-1", "session_id": "sess-1",
            "tool_name": "run_command", "healing_tier": "tier1_transparent",
            "healing_status": "healed", "remediation": "applied autofix rule",
            "status": "ok", "error_type": "SyntaxError", "error_message": "invalid syntax",
        }
        heal_span = map_tool_execution_to_openinference_span(heal_row)
        self.assertEqual(heal_span["name"], "AutoHeal: Tier1 (Emoji & Chatter Strip) -> run_command")
        self.assertEqual(heal_span["status"]["code"], 1)
        h_attrs = heal_span["attributes"]
        self.assertEqual(h_attrs.get("healing.tier"), "tier1_transparent")
        self.assertEqual(h_attrs.get("healing.status"), "healed")
        self.assertEqual(h_attrs.get("healing.remediation_hint"), "applied autofix rule")
        self.assertEqual(h_attrs.get("error.type"), "SyntaxError")
        self.assertEqual(h_attrs.get("error.message"), "invalid syntax")
        self.assertEqual(h_attrs.get("error.summary"), "invalid syntax")

        # Tier 2 strategy
        heal_row2 = {
            "execution_id": "heal-2", "session_id": "sess-1",
            "healing_tier": "tier2_diagnostic", "healing.strategy": "schema_repair",
            "healing_status": "repaired", "raw_input": "{bad json}", "output_value": '{"healed": true}',
            "status": "error",
        }
        heal_span2 = map_tool_execution_to_openinference_span(heal_row2)
        self.assertEqual(heal_span2["name"], "AutoHeal: Tier2 (Schema Repair)")
        self.assertEqual(heal_span2["status"]["code"], 1)
        self.assertEqual(heal_span2["attributes"].get("input.value"), "{bad json}")
        self.assertEqual(heal_span2["attributes"].get("output.value"), '{"healed": true}')
        self.assertEqual(heal_span2["attributes"].get("healing.strategy"), "schema_repair")

        # 3. Circuit breaker span naming and attributes
        breaker_row = {
            "execution_id": "brk-1", "session_id": "sess-1",
            "tool_name": "claude_service", "is_circuit_breaker": True,
            "status": "error", "error_message": "Circuit breaker threshold reached",
        }
        breaker_span = map_tool_execution_to_openinference_span(breaker_row)
        self.assertEqual(breaker_span["name"], "CircuitBreaker: claude_service [TRIPPED]")
        self.assertEqual(breaker_span["attributes"].get("openinference.span.kind"), "GUARDRAIL")

        # 4. Agent span naming and attributes
        agent_row = {
            "execution_id": "agent-root", "session_id": "sess-1",
            "span_kind": "AGENT", "agent_role": "code_engineer",
            "args_preview": "task prompt instructions", "status": "ok",
        }
        agent_span = map_tool_execution_to_openinference_span(agent_row)
        self.assertEqual(agent_span["name"], "Agent: code_engineer")
        a_attrs = agent_span["attributes"]
        self.assertEqual(a_attrs.get("openinference.span.kind"), "AGENT")
        self.assertEqual(a_attrs.get("agent.name"), "code_engineer")
        self.assertEqual(a_attrs.get("input.value"), "task prompt instructions")

    def test_strict_id_normalization_edge_cases(self):
        from phoenix_exporter import _to_trace_id, _to_span_id

        # Empty & zero fallbacks
        self.assertEqual(len(_to_trace_id("")), 32)
        self.assertEqual(len(_to_span_id("")), 16)
        self.assertEqual(len(_to_trace_id("0" * 32)), 32)
        self.assertNotEqual(_to_trace_id("0" * 32), "0" * 32)
        self.assertEqual(len(_to_span_id("0" * 16)), 16)
        self.assertNotEqual(_to_span_id("0" * 16), "0" * 16)

        # Short hex
        short_trace = _to_trace_id("abcdef1234")
        self.assertEqual(len(short_trace), 32)
        self.assertTrue(all(c in "0123456789abcdef" for c in short_trace))
        short_span = _to_span_id("1234")
        self.assertEqual(len(short_span), 16)
        self.assertTrue(all(c in "0123456789abcdef" for c in short_span))

        # Long arbitrary text
        long_trace = _to_trace_id("very-long-session-id-with-arbitrary-characters-1234567890")
        self.assertEqual(len(long_trace), 32)
        self.assertTrue(all(c in "0123456789abcdef" for c in long_trace))
        long_span = _to_span_id("excessively-long-execution-id-9876543210-abcdef-ghij")
        self.assertEqual(len(long_span), 16)
        self.assertTrue(all(c in "0123456789abcdef" for c in long_span))


if __name__ == "__main__":
    unittest.main()

