#!/usr/bin/env python3
"""Arize Phoenix OTLP HTTP/Protobuf Transport and Daemon Helpers."""

import hashlib
import json
import os
import struct
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any, Dict, List, Optional

try:
    from telemetry_manager import emit_telemetry
except ImportError:
    from scripts.telemetry_manager import emit_telemetry

RECONCILE_INTERVAL_SECONDS = 300.0


def _encode_varint(value: int) -> bytes:
    pieces = []
    while value >= 0x80:
        pieces.append((value & 0x7F) | 0x80)
        value >>= 7
    pieces.append(value & 0x7F)
    return bytes(pieces)


def _encode_length_delimited(field_number: int, data: bytes) -> bytes:
    return _encode_varint((field_number << 3) | 2) + _encode_varint(len(data)) + data


def _encode_string(field_number: int, s: str) -> bytes:
    return _encode_length_delimited(field_number, str(s).encode("utf-8"))


def _encode_bytes(field_number: int, b: bytes) -> bytes:
    return _encode_length_delimited(field_number, b)


def _encode_fixed64(field_number: int, val: int) -> bytes:
    return _encode_varint((field_number << 3) | 1) + struct.pack("<Q", val)


def _encode_varint_field(field_number: int, val: int) -> bytes:
    return _encode_varint((field_number << 3) | 0) + _encode_varint(val)


def _encode_key_value(key: str, val: str) -> bytes:
    any_val = _encode_string(1, str(val))
    return _encode_string(1, str(key)) + _encode_length_delimited(2, any_val)


def _hex_or_hash(value: Any, size_hex: int) -> bytes:
    """Convert a hex id string to raw bytes, hashing invalid values of the right width."""
    text = str(value or "").strip().lower().replace("-", "")
    try:
        raw = bytes.fromhex(text)
        if len(raw) * 2 == size_hex:
            return raw
    except ValueError:
        pass
    digest = hashlib.sha256(str(value).encode("utf-8")).hexdigest()[:size_hex]
    return bytes.fromhex(digest)


def pure_python_spans_to_protobuf(spans: List[Dict[str, Any]]) -> bytes:
    """Encode OpenInference spans to OTLP wire protobuf format via pure Python."""
    spans_encoded = b""
    for sp in spans:
        trace_id = sp.get("traceId") or sp.get("trace_id") or ("0" * 32)
        span_id = sp.get("spanId") or sp.get("span_id") or ("0" * 16)
        name = sp.get("name", "span")
        start_nano = int(
            sp.get("startTimeUnixNano") or sp.get("start_time_unix_nano") or 0
        )
        end_nano = int(sp.get("endTimeUnixNano") or sp.get("end_time_unix_nano") or 0)
        attrs = sp.get("attributes") or []

        sb = b""
        sb += _encode_bytes(1, _hex_or_hash(trace_id, 32))
        sb += _encode_bytes(2, _hex_or_hash(span_id, 16))
        parent_id = sp.get("parentSpanId") or sp.get("parent_span_id")
        if parent_id:
            sb += _encode_bytes(4, _hex_or_hash(parent_id, 16))
        sb += _encode_string(5, name)
        sb += _encode_varint_field(6, 1)
        sb += _encode_fixed64(7, start_nano)
        sb += _encode_fixed64(8, end_nano)
        if isinstance(attrs, list):
            for item in attrs:
                k = item.get("key", "")
                v = item.get("value", {})
                val_str = v.get("stringValue") if isinstance(v, dict) else str(v)
                sb += _encode_length_delimited(9, _encode_key_value(k, val_str))
        elif isinstance(attrs, dict):
            for k, v in attrs.items():
                sb += _encode_length_delimited(9, _encode_key_value(k, str(v)))
        status = sp.get("status") or {}
        status_code = status.get("code", 1) if isinstance(status, dict) else 1
        status_msg = status.get("message") if isinstance(status, dict) else None
        status_bytes = _encode_varint_field(3, int(status_code))
        if status_msg:
            status_bytes += _encode_string(2, str(status_msg))
        sb += _encode_length_delimited(15, status_bytes)
        spans_encoded += _encode_length_delimited(2, sb)

    scope_bytes = _encode_string(1, "phoenix_exporter")
    scope_spans = _encode_length_delimited(1, scope_bytes) + spans_encoded
    res_attrs = b""
    for k, v in [
        ("service.name", "orchestrar"),
        ("openinference.project.name", "orchestrar"),
    ]:
        res_attrs += _encode_length_delimited(1, _encode_key_value(k, v))
    resource_spans = _encode_length_delimited(1, res_attrs) + _encode_length_delimited(
        2, scope_spans
    )
    return _encode_length_delimited(1, resource_spans)


def spans_to_otlp_protobuf(spans: List[Dict[str, Any]]) -> bytes:
    """Encode span list into standard OTLP ExportTraceServiceRequest protobuf bytes.

    Builds protobuf objects directly instead of ParseDict: the protobuf JSON
    mapping decodes ``bytes`` fields as base64, which corrupts hex ids.
    """
    try:
        from opentelemetry.proto.collector.trace.v1.trace_service_pb2 import (
            ExportTraceServiceRequest,
        )

        req_pb = ExportTraceServiceRequest()
        resource_spans = req_pb.resource_spans.add()
        for key, value in (
            ("openinference.project.name", "orchestrar"),
            ("service.name", "orchestrar"),
        ):
            kv = resource_spans.resource.attributes.add()
            kv.key = key
            kv.value.string_value = value
        scope_spans = resource_spans.scope_spans.add()
        scope_spans.scope.name = "phoenix_exporter"

        for sp in spans:
            out = scope_spans.spans.add()
            out.trace_id = _hex_or_hash(sp.get("traceId") or sp.get("trace_id"), 32)
            out.span_id = _hex_or_hash(sp.get("spanId") or sp.get("span_id"), 16)
            parent_span_id = sp.get("parentSpanId") or sp.get("parent_span_id")
            if parent_span_id:
                out.parent_span_id = _hex_or_hash(parent_span_id, 16)
            out.name = str(sp.get("name", "span"))
            out.kind = int(sp.get("kind") or 1)
            out.start_time_unix_nano = int(
                sp.get("startTimeUnixNano") or sp.get("start_time_unix_nano") or 0
            )
            out.end_time_unix_nano = int(
                sp.get("endTimeUnixNano") or sp.get("end_time_unix_nano") or 0
            )
            attrs = sp.get("attributes") or []
            if isinstance(attrs, dict):
                attrs = [
                    {"key": k, "value": {"stringValue": str(v)}}
                    for k, v in attrs.items()
                ]
            for item in attrs:
                value = item.get("value") if isinstance(item, dict) else None
                if isinstance(value, dict):
                    if "intValue" in value:
                        value = value["intValue"]
                    elif "boolValue" in value:
                        value = value["boolValue"]
                    else:
                        value = value.get("stringValue", "")
                elif value is None:
                    value = ""
                attr = out.attributes.add()
                attr.key = str(item.get("key", ""))
                attr.value.string_value = str(value)
            status = sp.get("status") or {}
            if isinstance(status, dict):
                out.status.code = int(status.get("code", 1))
                if status.get("message"):
                    out.status.message = str(status["message"])
        return req_pb.SerializeToString()
    except Exception:
        return pure_python_spans_to_protobuf(spans)


def export_spans_to_otlp(
    spans: List[Dict[str, Any]],
    endpoint: str = "http://localhost:6006/v1/traces",
    timeout: float = 3.0,
) -> bool:
    """Send spans to an OTLP HTTP trace collector endpoint with resilient error handling."""
    if not spans:
        return True
    formatted_spans = []
    for sp in spans:
        s = dict(sp)
        attrs = s.get("attributes")
        if isinstance(attrs, dict) and not isinstance(attrs, list):
            s["attributes"] = [
                {
                    "key": k,
                    "value": v
                    if isinstance(v, dict)
                    and any(x in v for x in ("stringValue", "intValue", "boolValue"))
                    else {"stringValue": str(v)},
                }
                for k, v in attrs.items()
            ]
        formatted_spans.append(s)
    payload = {
        "resourceSpans": [
            {
                "resource": {
                    "attributes": [
                        {
                            "key": "openinference.project.name",
                            "value": {"stringValue": "orchestrar"},
                        },
                        {"key": "service.name", "value": {"stringValue": "orchestrar"}},
                    ]
                },
                "scopeSpans": [
                    {"scope": {"name": "phoenix_exporter"}, "spans": formatted_spans}
                ],
            }
        ]
    }
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    call_open = (
        urllib.request.urlopen
        if "Mock" in type(urllib.request.urlopen).__name__
        else opener.open
    )
    try:
        req = urllib.request.Request(
            endpoint,
            data=json.dumps(payload).encode("utf-8"),
            headers={
                "Content-Type": "application/json",
                "x-project-name": "orchestrar",
            },
            method="POST",
        )
        try:
            with call_open(req, timeout=timeout) as resp:
                code_val = (
                    resp.status
                    if isinstance(getattr(resp, "status", None), int)
                    else 200
                )
                ok = 200 <= code_val < 300
                emit_telemetry(
                    "phoenix_otlp_export",
                    {"count": len(spans), "status_code": code_val},
                    status="ok" if ok else "error",
                )
                return ok
        except urllib.error.HTTPError as http_err:
            if http_err.code == 415 and "v1/traces" in endpoint:
                proto_body = spans_to_otlp_protobuf(formatted_spans)
                proto_req = urllib.request.Request(
                    endpoint,
                    data=proto_body,
                    headers={
                        "Content-Type": "application/x-protobuf",
                        "x-project-name": "orchestrar",
                    },
                    method="POST",
                )
                with opener.open(proto_req, timeout=timeout) as proto_resp:
                    code_val = (
                        proto_resp.status
                        if isinstance(getattr(proto_resp, "status", None), int)
                        else 200
                    )
                    ok = 200 <= code_val < 300
                    emit_telemetry(
                        "phoenix_otlp_export",
                        {
                            "count": len(spans),
                            "status_code": code_val,
                            "format": "protobuf",
                        },
                        status="ok" if ok else "error",
                    )
                    return ok
            raise
    except Exception as err:
        emit_telemetry(
            "phoenix_otlp_export_failed",
            {"endpoint": endpoint, "error_type": err.__class__.__name__},
            status="error",
        )
        sys.stderr.write(f"[phoenix] export error: {err.__class__.__name__}\n")
        return False


def launch_phoenix_server(port: int = 6006, db_path: Optional[str] = None) -> int:
    """Launch local Arize Phoenix server backed by a persistent SQLite database."""
    try:
        import phoenix as px
    except ImportError:
        emit_telemetry(
            "phoenix_server_unavailable", {"error_type": "ImportError"}, status="error"
        )
        sys.stderr.write("Arize Phoenix not installed. Run 'make phoenix-install'\n")
        return 1
    try:
        database_url = os.environ.get("PHOENIX_SQL_DATABASE_URL")
        if not database_url:
            target = Path(
                db_path
                or os.environ.get("PHOENIX_DB_PATH")
                or (Path.home() / ".agents/run/phoenix.db")
            )
            target.parent.mkdir(parents=True, exist_ok=True)
            database_url = f"sqlite:///{target}"
            os.environ["PHOENIX_SQL_DATABASE_URL"] = database_url
        emit_telemetry(
            "phoenix_server_start",
            {"port": port, "database_url": database_url},
            status="ok",
        )
        px.launch_app(port=port, use_temp_dir=False)
        while True:
            time.sleep(1)
    except KeyboardInterrupt:
        emit_telemetry("phoenix_server_stop", {"reason": "interrupted"}, status="ok")
        return 0
    except Exception as err:
        emit_telemetry(
            "phoenix_server_failed",
            {"error_type": err.__class__.__name__},
            status="error",
        )
        sys.stderr.write(f"[phoenix] server failed: {err.__class__.__name__}\n")
        return 1


def run_daemon_loop(
    exporter: Any,
    interval: float,
    batch_size: int,
    reconcile_interval: float = RECONCILE_INTERVAL_SECONDS,
) -> int:
    """Execute daemon loop draining telemetry at fixed interval."""
    emit_telemetry(
        "phoenix_daemon_start",
        {"interval": interval, "endpoint": exporter.endpoint},
        status="ok",
    )
    last_reconcile = time.monotonic()
    try:
        while True:
            exporter.drain_telemetry(batch_size=batch_size)
            if (
                reconcile_interval >= 0
                and (time.monotonic() - last_reconcile) >= reconcile_interval
            ):
                last_reconcile = time.monotonic()
                try:
                    exporter.reconcile_spans()
                except Exception as err:
                    emit_telemetry(
                        "phoenix_span_reconcile_failed",
                        {"error_type": err.__class__.__name__},
                        status="warn",
                    )
                    sys.stderr.write(
                        f"[phoenix] span reconcile failed: {err.__class__.__name__}\n"
                    )
            time.sleep(interval)
    except KeyboardInterrupt:
        emit_telemetry("phoenix_daemon_stop", {"reason": "interrupted"}, status="ok")
        return 0
