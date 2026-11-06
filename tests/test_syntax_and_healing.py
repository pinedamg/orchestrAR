#!/usr/bin/env python3
"""Tests for TypeScript/TSX syntax validation and auto_heal memory integration."""
import datetime
import sys
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from scripts import auto_heal
from scripts import validate_syntax


import shutil

class TestSyntaxAndHealing(unittest.TestCase):
    def setUp(self):
        self.orig_memory_path = auto_heal.MEMORY_PATH
        self.temp_mem = tempfile.NamedTemporaryFile(suffix=".json", delete=False)
        shutil.copyfile(self.orig_memory_path, self.temp_mem.name)
        auto_heal.MEMORY_PATH = Path(self.temp_mem.name)

    def tearDown(self):
        auto_heal.MEMORY_PATH = self.orig_memory_path
        if Path(self.temp_mem.name).exists():
            Path(self.temp_mem.name).unlink()

    def test_typescript_valid_syntax(self):
        with tempfile.NamedTemporaryFile(suffix=".ts", mode="w", delete=False) as f:
            f.write("const num: number = 42;\nfunction add(a: number, b: number): number { return a + b; }\n")
            temp_ts = Path(f.name)
        try:
            ok, err = validate_syntax.validate_file(temp_ts)
            self.assertTrue(ok)
            self.assertEqual(err, "")
        finally:
            if temp_ts.exists():
                temp_ts.unlink()

    def test_tsx_valid_syntax(self):
        with tempfile.NamedTemporaryFile(suffix=".tsx", mode="w", delete=False) as f:
            f.write("import React from 'react';\nexport const Button = () => <button>Click</button>;\n")
            temp_tsx = Path(f.name)
        try:
            ok, err = validate_syntax.validate_file(temp_tsx)
            self.assertTrue(ok)
            self.assertEqual(err, "")
        finally:
            if temp_tsx.exists():
                temp_tsx.unlink()

    def test_typescript_invalid_syntax(self):
        with tempfile.NamedTemporaryFile(suffix=".ts", mode="w", delete=False) as f:
            f.write("const num: = 42;\n")
            temp_ts = Path(f.name)
        try:
            ok, err = validate_syntax.validate_file(temp_ts)
            self.assertFalse(ok)
            self.assertIn("SyntaxError", err)
        finally:
            if temp_ts.exists():
                temp_ts.unlink()

    def test_tsx_invalid_syntax(self):
        with tempfile.NamedTemporaryFile(suffix=".tsx", mode="w", delete=False) as f:
            f.write("export const Comp = () => <div>Hello\n")
            temp_tsx = Path(f.name)
        try:
            ok, err = validate_syntax.validate_file(temp_tsx)
            self.assertFalse(ok)
            self.assertIn("SyntaxError", err)
        finally:
            if temp_tsx.exists():
                temp_tsx.unlink()

    def test_auto_heal_last_seen_update(self):
        # get_resolutions_for_error is read-only for gate evaluation safety
        res = auto_heal.get_resolutions_for_error("File exceeds 400 lines")
        self.assertTrue(len(res) > 0)
        self.assertIn("[ID: ERR-004]", res[0])

        # match_error updates last_seen in memory
        matched = auto_heal.match_error("File exceeds 400 lines", exit_on_complete=False)
        self.assertTrue(len(matched) > 0)

        patterns = auto_heal.load_memory()
        matched_in_mem = [p for p in patterns if p.get("id") == "ERR-004"]
        self.assertTrue(len(matched_in_mem) > 0)
        self.assertEqual(matched_in_mem[0].get("last_seen"), datetime.date.today().isoformat())


if __name__ == "__main__":
    unittest.main()
