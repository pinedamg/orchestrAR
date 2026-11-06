#!/usr/bin/env python3
"""Hierarchy contract tests for the Arize Phoenix exporter bridge."""
import shutil
import sqlite3
import sys
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.append(str(SCRIPTS_DIR))

from telemetry_manager import HarnessTelemetryManager


class TestPhoenixHierarchy(unittest.TestCase):
    """Contract tests for AGENT -> subagent -> TOOL -> GUARDRAIL ingestion."""

    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.telemetry_path = Path(self.temp_dir) / "harness_telemetry.db"
        self.state_path = Path(self.temp_dir) / "harness.db"
        self.manager = HarnessTelemetryManager(db_path=self.telemetry_path)
        self.state_conn = sqlite3.connect(self.state_path)
        self.state_conn.executescript(
            """
            CREATE TABLE agent_spans (span_id TEXT PRIMARY KEY, session_id TEXT, parent_role TEXT,
                agent_role TEXT, status TEXT, prompt_preview TEXT, response_preview TEXT,
                est_tokens INTEGER, duration_ms REAL, started_at REAL, updated_at REAL);
            CREATE TABLE tool_invocations (invocation_id TEXT PRIMARY KEY, session_id TEXT,
                tool_name TEXT NOT NULL, args_hash TEXT, risk_tier TEXT NOT NULL,
                decision TEXT NOT NULL, created_at REAL NOT NULL);
            CREATE TABLE hitl_approvals (token TEXT PRIMARY KEY, command_hash TEXT NOT NULL,
                approved_by TEXT NOT NULL, created_at REAL NOT NULL, consumed_at REAL);
            """
        )
        self.state_conn.execute(
            "INSERT INTO agent_spans VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);",
            ("agent-1", "sess-h", "orchestrator", "executor", "completed",
             "do the thing", "done", 42, 1000.0, 1000.0, 1001.0),
        )
        self.state_conn.execute(
            "INSERT INTO tool_invocations VALUES (?, ?, ?, ?, ?, ?, ?);",
            ("inv-gate-1", "sess-h", "run_command", "h1", "hitl", "deny", 1000.6),
        )
        self.state_conn.execute(
            "INSERT INTO hitl_approvals VALUES (?, ?, ?, ?, ?);",
            ("tok-1", "h1", "operator", 1000.7, 1060.7),
        )
        self.state_conn.commit()
        conn = sqlite3.connect(self.telemetry_path)
        conn.execute(
            """INSERT INTO tool_executions (execution_id, session_id, tool_name, args_hash,
               args_preview, status, exit_code, duration_ms, error_type, error_message, created_at)
               VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);""",
            ("exec-1", "sess-h", "run_command", "h0", "{}", "ok", 0, 50.0, None, None, 1000.5),
        )
        conn.commit()
        conn.close()

    def tearDown(self):
        self.state_conn.close()
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def _capture_full_resync(self):
        from phoenix_exporter import PhoenixExporter
        captured = []
        exporter = PhoenixExporter(
            db_path=self.telemetry_path, state_db_path=self.state_path,
            endpoint="http://127.0.0.1:1/v1/traces",
        )
        exporter.export_spans = lambda spans: (captured.extend(spans), True)[1]
        exporter.full_resync(batch_size=100)
        return captured

    def test_full_resync_builds_parented_openinference_tree(self):
        from phoenix_span_mappers import _root_span_id, _to_span_id

        captured = self._capture_full_resync()
        unique = {span["spanId"]: span for span in captured}
        kinds = {span["attributes"].get("openinference.span.kind") for span in unique.values()}
        self.assertEqual(kinds, {"AGENT", "TOOL", "GUARDRAIL"})

        agent_id = _to_span_id("agent-1")
        tool_span = next(s for s in unique.values() if s["attributes"].get("openinference.span.kind") == "TOOL")
        self.assertEqual(tool_span["parentSpanId"], agent_id)

        gate_span = next(s for s in unique.values() if s["name"].startswith("Guardrail: DENY"))
        self.assertEqual(gate_span["spanId"], _to_span_id("inv-gate-1"))
        self.assertEqual(gate_span["parentSpanId"], agent_id)
        self.assertEqual(gate_span["status"]["code"], 2)

        hitl_span = next(s for s in unique.values() if s["name"].startswith("HITL:"))
        self.assertEqual(hitl_span["parentSpanId"], gate_span["spanId"])

        root = unique[_root_span_id("sess-h")]
        self.assertNotIn("parentSpanId", root)
        orphans = [s for s in unique.values() if s.get("parentSpanId") and s["parentSpanId"] not in unique]
        self.assertEqual(orphans, [])

    def test_root_span_bounds_include_event_durations(self):
        from phoenix_span_mappers import _root_span_id

        captured = self._capture_full_resync()
        unique = {span["spanId"]: span for span in captured}
        root = unique[_root_span_id("sess-h")]
        self.assertGreater(root["endTimeUnixNano"], root["startTimeUnixNano"])

    def test_protobuf_roundtrip_preserves_ids_parent_and_status(self):
        from phoenix_transport import spans_to_otlp_protobuf

        try:
            from opentelemetry.proto.collector.trace.v1.trace_service_pb2 import ExportTraceServiceRequest
        except ImportError:
            self.skipTest("opentelemetry protobuf not installed")
        captured = self._capture_full_resync()
        unique = list({span["spanId"]: span for span in captured}.values())
        req = ExportTraceServiceRequest()
        req.ParseFromString(spans_to_otlp_protobuf(unique))
        wire = req.resource_spans[0].scope_spans[0].spans
        self.assertEqual(len(wire), len(unique))
        expected_ids = {span["spanId"] for span in unique}
        self.assertEqual({span.span_id.hex() for span in wire}, expected_ids)
        for span in wire:
            if span.parent_span_id:
                self.assertIn(span.parent_span_id.hex(), expected_ids)
        error_codes = {span.status.code for span in wire}
        self.assertEqual(error_codes, {1, 2})


if __name__ == "__main__":
    unittest.main()
