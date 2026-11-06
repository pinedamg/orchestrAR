#!/usr/bin/env python3
"""
Unit tests for dev server lifecycle and readiness probe wrapper scripts/service_ready.py
and command safety gate integration.
"""
import http.server
import json
import os
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
SERVICE_READY = SCRIPTS_DIR / "service_ready.py"
COMMAND_SAFETY_GATE = SCRIPTS_DIR / "command_safety_gate.py"


def get_free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("", 0))
        return s.getsockname()[1]


class _QuietHandler(http.server.BaseHTTPRequestHandler):
    log_message = lambda self, *args: None

    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"OK")


def start_mock_server(port: int) -> http.server.HTTPServer:
    server = http.server.HTTPServer(("127.0.0.1", port), _QuietHandler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    return server


def run_service_ready(args: list[str], env: dict | None = None, timeout: int = 15) -> subprocess.CompletedProcess:
    cmd = [sys.executable, str(SERVICE_READY)] + args
    return subprocess.run(cmd, capture_output=True, text=True, timeout=timeout, env=env)


class TestServiceReady(unittest.TestCase):
    """Unit tests for service_ready.py CLI and command safety gate integration."""

    def setUp(self):
        # Detect if sandbox blocks loopback sockets
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            s.bind(('127.0.0.1', 0))
            p = s.getsockname()[1]
            s.listen(1)
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as c:
                if c.connect_ex(('127.0.0.1', p)) != 0:
                    self.skipTest('Sandbox blocks loopback networking')

        self._orig_no_proxy = os.environ.get("no_proxy")
        self._orig_NO_PROXY = os.environ.get("NO_PROXY")
        os.environ["no_proxy"] = "localhost,127.0.0.1"
        os.environ["NO_PROXY"] = "localhost,127.0.0.1"
        self.temp_dir = tempfile.TemporaryDirectory()
        self.tmp_db = Path(self.temp_dir.name) / "test_harness.db"
        self.env = {
            **os.environ,
            "HARNESS_STATE_DB": str(self.tmp_db),
            "no_proxy": "localhost,127.0.0.1",
            "NO_PROXY": "localhost,127.0.0.1",
        }

    def tearDown(self):
        self.temp_dir.cleanup()
        if self._orig_no_proxy is None:
            os.environ.pop("no_proxy", None)
        else:
            os.environ["no_proxy"] = self._orig_no_proxy

        if self._orig_NO_PROXY is None:
            os.environ.pop("NO_PROXY", None)
        else:
            os.environ["NO_PROXY"] = self._orig_NO_PROXY

    def _run_gate(self, cmd: str) -> dict:
        proc = subprocess.run(
            [sys.executable, str(COMMAND_SAFETY_GATE)],
            input=json.dumps({"CommandLine": cmd}),
            capture_output=True,
            text=True,
            env=self.env,
        )
        return json.loads(proc.stdout.strip())

    def test_port_already_open_immediate_success(self):
        port = get_free_port()
        server = start_mock_server(port)
        try:
            proc = run_service_ready(["--port", str(port)], env=self.env)
            self.assertEqual(proc.returncode, 0, f"service_ready failed: {proc.stderr}")
            data = json.loads(proc.stdout)
            self.assertEqual(data.get("status"), "READY")
            self.assertEqual(data.get("port"), port)
            self.assertIn("elapsed_seconds", data)
        finally:
            server.shutdown()
            server.server_close()

    def test_server_launch_and_ready_detection(self):
        port = get_free_port()
        cmd = (
            f'{sys.executable} -c "'
            f'import time, http.server; '
            f'time.sleep(0.2); '
            f'http.server.HTTPServer((\'127.0.0.1\', {port}), '
            f'http.server.SimpleHTTPRequestHandler).serve_forever()"'
        )
        try:
            proc = run_service_ready(["--port", str(port), "--cmd", cmd], env=self.env, timeout=10)
            self.assertEqual(proc.returncode, 0, f"service_ready failed: {proc.stderr}")
            data = json.loads(proc.stdout)
            self.assertEqual(data.get("status"), "READY")
            self.assertTrue(data.get("detached", False))
            resp = urllib.request.urlopen(f"http://127.0.0.1:{port}", timeout=2)
            self.assertEqual(resp.status, 200)
        finally:
            run_service_ready(["--port", str(port), "--stop"], env=self.env)

    def test_process_failure_premature_exit(self):
        port = get_free_port()
        crash_cmd = f'{sys.executable} -c "import sys; sys.stderr.write(\'crash\\n\'); sys.exit(2)"'
        proc = run_service_ready(["--port", str(port), "--cmd", crash_cmd], env=self.env)
        self.assertEqual(proc.returncode, 1)
        output = proc.stdout + proc.stderr
        self.assertIn("crash", output)
        self.assertTrue("premature" in output.lower() or "exit" in output.lower())

    def test_timeout_behavior(self):
        port = get_free_port()
        sleep_cmd = f'{sys.executable} -c "import time; time.sleep(10)"'
        proc = run_service_ready(["--port", str(port), "--timeout", "2", "--cmd", sleep_cmd], env=self.env)
        self.assertEqual(proc.returncode, 1)
        data = json.loads(proc.stdout)
        self.assertEqual(data.get("status"), "TIMEOUT")
        self.assertTrue("log_tail" in data or "logs" in data or len(proc.stdout.splitlines()) >= 1)

    def test_check_only_flag(self):
        port = get_free_port()
        marker = Path(self.temp_dir.name) / "ran.txt"
        cmd = f'{sys.executable} -c "open(\'{marker}\', \'w\').write(\'1\')"'
        proc_down = run_service_ready(["--port", str(port), "--check-only", "--cmd", cmd], env=self.env)
        self.assertEqual(proc_down.returncode, 1)
        self.assertFalse(marker.exists())
        server = start_mock_server(port)
        try:
            proc_up = run_service_ready(["--port", str(port), "--check-only", "--cmd", cmd], env=self.env)
            self.assertEqual(proc_up.returncode, 0)
            self.assertFalse(marker.exists())
        finally:
            server.shutdown()
            server.server_close()

    def test_stop_flag(self):
        port = get_free_port()
        proc = subprocess.Popen(
            [sys.executable, "-m", "http.server", str(port)],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        time.sleep(0.3)
        try:
            stop_res = run_service_ready(["--port", str(port), "--stop"], env=self.env)
            self.assertEqual(stop_res.returncode, 0)
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
                self.assertNotEqual(s.connect_ex(("127.0.0.1", port)), 0)
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()

    def test_auto_detect_port(self):
        tmp = Path(self.temp_dir.name) / "web_app"
        tmp.mkdir()
        (tmp / "vite.config.ts").write_text("export default { server: { port: 5173 } };\n")
        proc1 = subprocess.run(
            [sys.executable, str(SERVICE_READY), "--check-only"],
            cwd=str(tmp),
            capture_output=True,
            text=True,
            env=self.env,
        )
        self.assertTrue("5173" in proc1.stdout or "5173" in proc1.stderr)
        proc2 = run_service_ready(["--cmd", "vite --port 8080", "--check-only"], env=self.env)
        self.assertTrue("8080" in proc2.stdout or "8080" in proc2.stderr)

    def test_command_safety_gate_blocks(self):
        res1 = self._run_gate("sleep 3 && curl http://localhost:3000")
        self.assertEqual(res1.get("decision"), "deny")
        self.assertIn("service_ready.py", res1.get("reason", ""))

        res2 = self._run_gate("python3 -m http.server 8080")
        self.assertEqual(res2.get("decision"), "deny")
        reason2 = res2.get("reason", "").lower()
        self.assertTrue("ad-hoc" in reason2 or "blocked" in reason2 or "server" in reason2)

        res3 = self._run_gate("task dev")
        self.assertEqual(res3.get("decision"), "deny")
        self.assertIn("service_ready.py", res3.get("reason", ""))


if __name__ == "__main__":
    unittest.main()
