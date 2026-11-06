#!/usr/bin/env python3
"""
Telemetry & Live Multi-Session Dashboard Server (Zero-Token Local Observability)
Serves live agent DAG states across all sessions/workspaces, tool executions, and gate metrics via SSE.
Memory: <15MB, Dependencies: Standard Library only.
"""
import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any, Dict, List

from harness_state import HarnessStateManager

UI_PATH = Path(__file__).resolve().parent.parent / "ui" / "index.html"
BRAIN_DIR = Path.home() / ".gemini/antigravity-cli/brain"


def _read_brain_tail(session_id: str) -> Dict[str, Any]:
    t_file = BRAIN_DIR / session_id / ".system_generated/logs/transcript.jsonl"
    if not t_file.is_file():
        return {}
    try:
        with open(t_file, "rb") as f:
            f.seek(0, os.SEEK_END)
            size = f.tell()
            f.seek(max(0, size - 8192), os.SEEK_SET)
            lines = f.read().decode("utf-8", errors="ignore").splitlines()
        for line in reversed(lines):
            if not line.strip().startswith("{"):
                continue
            obj = json.loads(line)
            content = str(obj.get("content") or obj.get("thinking") or "")[:240]
            t_calls = obj.get("tool_calls") or []
            last_tool = t_calls[-1].get("name", "") if t_calls and isinstance(t_calls[-1], dict) else ""
            return {"last_text": content, "last_tool": last_tool, "mtime": t_file.stat().st_mtime}
    except Exception as err:
        sys.stderr.write(f"[TelemetryServer] brain read notice: {err}\n")
    return {}


def discover_live_sessions(state: Dict[str, Any]) -> List[Dict[str, Any]]:
    now = time.time()
    by_id: Dict[str, Dict[str, Any]] = {}
    for cid, lock in (state.get("active_locks") or {}).items():
        tail = _read_brain_tail(str(cid))
        by_id[str(cid)] = {
            "session_id": str(cid), "label": f"Session {str(cid)[:8]}",
            "workspace_id": lock.get("role", "agent"), "pane_id": lock.get("role", "active"),
            "cwd": "", "status": "working" if lock.get("status") == "pending" else lock.get("status", "working"),
            "focused": True, "last_text": tail.get("last_text", ""),
            "last_tool": tail.get("last_tool", ""), "updated_at": lock.get("timestamp", now),
        }
    for inv in state.get("tool_invocations", []):
        sid = str(inv.get("session_id") or "global")
        if sid not in by_id:
            tail = _read_brain_tail(sid)
            by_id[sid] = {
                "session_id": sid, "label": f"Session {sid[:8]}", "workspace_id": "-",
                "pane_id": "sqlite", "cwd": "", "status": "idle", "focused": False,
                "last_text": tail.get("last_text", ""), "last_tool": inv.get("tool_name", ""),
                "updated_at": inv.get("created_at", now)
            }
        by_id[sid]["event_count"] = by_id[sid].get("event_count", 0) + 1
    for sp in state.get("recent_spans", []):
        sid = str(sp.get("session_id") or "global")
        if sid not in by_id:
            by_id[sid] = {
                "session_id": sid, "label": f"Session {sid[:8]}", "workspace_id": "-",
                "pane_id": sp.get("agent_role", "span"), "cwd": "", "status": sp.get("status", "idle"),
                "focused": False, "last_text": sp.get("response_preview", ""),
                "last_tool": sp.get("agent_role", ""), "updated_at": sp.get("updated_at", now)
            }
        by_id[sid]["est_tokens"] = by_id[sid].get("est_tokens", 0) + int(sp.get("est_tokens") or 0)
    return sorted(by_id.values(), key=lambda x: (0 if x.get("status") in ("working", "running") else 1, -float(x.get("updated_at") or 0)))


ALLOWED_ORIGINS = {"http://127.0.0.1:8765", "http://localhost:8765"}


class TelemetryHandler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    manager: HarnessStateManager = None

    def log_message(self, fmt: str, *args: Any) -> None:
        if os.environ.get("DEBUG_TELEMETRY"):
            sys.stderr.write(f"[TelemetryServer] {fmt % args}\n")

    def _build_full_state(self) -> Dict[str, Any]:
        st = self.manager.get_live_dashboard_state()
        st["sessions"] = discover_live_sessions(st)
        return st

    def _send_bytes(self, payload: bytes, ctype: str, status: int = 200) -> None:
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(payload)))
        self.send_header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
        origin = self.headers.get("Origin")
        if origin in ALLOWED_ORIGINS:
            self.send_header("Access-Control-Allow-Origin", origin)
            self.send_header("Vary", "Origin")
        self.end_headers()
        self.wfile.write(payload)

    def do_GET(self) -> None:
        path = self.path.split("?")[0]
        if path == "/":
            self._handle_ui()
        elif path == "/api/state":
            self._handle_state()
        elif path == "/api/stream":
            self._handle_stream()
        else:
            self.send_error(404, "Not Found")

    def _handle_ui(self) -> None:
        if not UI_PATH.is_file():
            self.send_error(404, "UI not found.")
            return
        self._send_bytes(UI_PATH.read_bytes(), "text/html; charset=utf-8")

    def _handle_state(self) -> None:
        try:
            data = json.dumps(self._build_full_state()).encode("utf-8")
            self._send_bytes(data, "application/json; charset=utf-8")
        except Exception as err:
            sys.stderr.write(f"[TelemetryServer] State error: {err}\n")
            self._send_bytes(json.dumps({"error": str(err)}).encode("utf-8"), "application/json", 500)

    def _handle_stream(self) -> None:
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream; charset=utf-8")
        self.send_header("Cache-Control", "no-store, no-cache, must-revalidate")
        self.send_header("Connection", "keep-alive")
        self.send_header("X-Accel-Buffering", "no")
        origin = self.headers.get("Origin")
        if origin in ALLOWED_ORIGINS:
            self.send_header("Access-Control-Allow-Origin", origin)
            self.send_header("Vary", "Origin")
        self.end_headers()
        self._stream_loop()

    def _stream_loop(self) -> None:
        last_hash = ""
        ticks = 0
        while True:
            try:
                state = self._build_full_state()
                VolatileStrip = {k: v for k, v in state.items() if k != "timestamp"}
                curr_hash = hashlib.sha256(json.dumps(VolatileStrip, sort_keys=True).encode("utf-8")).hexdigest()
                if curr_hash != last_hash or ticks % 4 == 0:
                    last_hash = curr_hash
                    self.wfile.write(f"data: {json.dumps(state)}\n\n".encode("utf-8"))
                    self.wfile.flush()
                ticks += 1
                time.sleep(0.6)
            except (BrokenPipeError, ConnectionResetError):
                break
            except Exception as err:
                sys.stderr.write(f"[TelemetryServer] Stream closed: {err}\n")
                break


def run_server(host: str = "127.0.0.1", port: int = 8765) -> None:
    TelemetryHandler.manager = HarnessStateManager()
    server = ThreadingHTTPServer((host, port), TelemetryHandler)
    server.daemon_threads = True
    print(f"Antigravity Telemetry Server running at http://{host}:{port}/")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\nTelemetry server stopped.")
    finally:
        server.server_close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Antigravity Live Telemetry Server")
    parser.add_argument("--host", type=str, default=os.environ.get("TELEMETRY_HOST", "127.0.0.1"))
    parser.add_argument("--port", type=int, default=int(os.environ.get("TELEMETRY_PORT", "8765")))
    parser.add_argument("--demo", action="store_true", help="Seed interactive multi-tier demo telemetry session")
    args = parser.parse_args()
    if args.demo:
        import tempfile
        from telemetry_demo_seed import seed_demo_telemetry

        demo_dir = Path(tempfile.mkdtemp(prefix="orchestrar-demo-"))
        state_db = demo_dir / "harness.db"
        tel_db = demo_dir / "harness_telemetry.db"
        os.environ["HARNESS_STATE_DB"] = str(state_db)
        os.environ["HARNESS_TELEMETRY_DB"] = str(tel_db)
        seed_demo_telemetry(state_db, tel_db)
        print(f"==> orchestrAR Interactive Demo Session seeded at http://{args.host}:{args.port}/ (DB: {demo_dir})")
    run_server(host=args.host, port=args.port)

