#!/usr/bin/env python3
"""
Unit tests for scripts/chrome_unlock.py
"""
import os
import socket
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.append(str(SCRIPTS_DIR))

import chrome_unlock


def tearDownModule():
    pass


class TestChromeUnlock(unittest.TestCase):
    def setUp(self):
        self.temp_dir = tempfile.TemporaryDirectory()
        self.profile = Path(self.temp_dir.name)

    def tearDown(self):
        self.temp_dir.cleanup()

    def test_no_lock(self):
        res = chrome_unlock.unlock_chrome_profile(self.profile)
        self.assertFalse(res)

    def test_stale_symlink_removal(self):
        lock = self.profile / "SingletonLock"
        sock = self.profile / "SingletonSocket"
        cookie = self.profile / "SingletonCookie"
        os.symlink("dummyhost-999999", lock)
        sock.write_text("socket")
        cookie.write_text("cookie")

        res = chrome_unlock.unlock_chrome_profile(self.profile)
        self.assertTrue(res)
        self.assertFalse(lock.is_symlink() or lock.exists())
        self.assertFalse(sock.exists())
        self.assertFalse(cookie.exists())

    @patch("chrome_unlock.get_process_ppid", return_value=1)
    def test_process_termination(self, _mock_ppid):
        proc = subprocess.Popen(["sleep", "30"])
        try:
            lock = self.profile / "SingletonLock"
            os.symlink(f"localhost-{proc.pid}", lock)
            res = chrome_unlock.unlock_chrome_profile(self.profile)
            self.assertTrue(res)
            time.sleep(0.3)
            self.assertIsNotNone(proc.poll())
            self.assertFalse(lock.is_symlink() or lock.exists())
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()

    def test_active_child_process_not_killed(self):
        proc = subprocess.Popen(["sleep", "30"])
        try:
            lock = self.profile / "SingletonLock"
            os.symlink(f"localhost-{proc.pid}", lock)
            # proc has ppid == os.getpid() > 1
            res = chrome_unlock.unlock_chrome_profile(self.profile)
            self.assertFalse(res)
            self.assertIsNone(proc.poll())
            self.assertTrue(lock.is_symlink() or lock.exists())
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()

    def test_alive_chrome_with_devtools_active_port_not_killed(self):
        server_sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        server_sock.bind(("127.0.0.1", 0))
        server_sock.listen(1)
        port = server_sock.getsockname()[1]

        proc = subprocess.Popen(["sleep", "30"])
        try:
            port_file = self.profile / "DevToolsActivePort"
            port_file.write_text(f"{port}\n/devtools/browser/fake-guid\n")
            lock = self.profile / "SingletonLock"
            os.symlink(f"localhost-{proc.pid}", lock)

            res = chrome_unlock.unlock_chrome_profile(self.profile)
            self.assertFalse(res)
            self.assertTrue(lock.is_symlink() or lock.exists())
            self.assertIsNone(proc.poll())
        finally:
            server_sock.close()
            if proc.poll() is None:
                proc.kill()
                proc.wait()

    @patch("chrome_unlock.get_process_ppid", return_value=1)
    def test_zombie_with_devtools_active_port_unresponsive_killed(self, _mock_ppid):
        s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        s.bind(("127.0.0.1", 0))
        unused_port = s.getsockname()[1]
        s.close()

        port_file = self.profile / "DevToolsActivePort"
        port_file.write_text(f"{unused_port}\n/devtools/browser/fake-guid\n")
        proc = subprocess.Popen(["sleep", "30"])
        try:
            lock = self.profile / "SingletonLock"
            os.symlink(f"localhost-{proc.pid}", lock)

            res = chrome_unlock.unlock_chrome_profile(self.profile)
            self.assertTrue(res)
            time.sleep(0.3)
            self.assertIsNotNone(proc.poll())
            self.assertFalse(lock.is_symlink() or lock.exists())
            self.assertFalse(port_file.exists())
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()

    def test_get_process_ppid(self):
        proc = subprocess.Popen(["sleep", "5"])
        try:
            ppid = chrome_unlock.get_process_ppid(proc.pid)
            self.assertEqual(ppid, os.getpid())
        finally:
            proc.kill()
            proc.wait()
        self.assertIsNone(chrome_unlock.get_process_ppid(-999999))

    def test_cli_invocation(self):
        cli = SCRIPTS_DIR / "chrome_unlock.py"
        proc = subprocess.run(
            [sys.executable, str(cli), str(self.profile)],
            capture_output=True,
            text=True,
        )
        self.assertEqual(proc.returncode, 0)
        self.assertIn("Unlocked:", proc.stdout)


if __name__ == "__main__":
    unittest.main()
