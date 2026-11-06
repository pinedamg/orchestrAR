"""Validates deterministic syntax verification and auto-heal pattern retrieval."""
import json
import sys
import tempfile
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
MEMORY_FILE = REPO_ROOT / "memory/error_patterns.json"

if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from scripts import auto_heal  # noqa: E402
from scripts import validate_syntax  # noqa: E402


class TestAutoHealPatterns(unittest.TestCase):
    def test_memory_file_integrity_and_schema(self):
        self.assertTrue(MEMORY_FILE.exists(), f"Missing memory file {MEMORY_FILE}")
        data = json.loads(MEMORY_FILE.read_text(encoding="utf-8"))
        self.assertIsInstance(data, list, "error_patterns.json must contain a JSON list")
        self.assertGreater(len(data), 0, "error_patterns.json must not be empty")

        for pattern in data:
            self.assertIn("id", pattern)
            self.assertIn("signature", pattern)
            self.assertIn("resolution", pattern)
            self.assertIn("root_cause", pattern)
            self.assertTrue(pattern.get("verified", False), f"Pattern {pattern.get('id')} must be verified")

    def test_auto_heal_pattern_retrieval(self):
        resolutions = auto_heal.get_resolutions_for_error("File exceeds 400 lines (God File Violation)")
        self.assertGreater(len(resolutions), 0, "Failed to retrieve resolution for God File Violation")
        self.assertTrue(any("ERR-004" in r or "Decompose" in r for r in resolutions))

    def test_detects_python_syntax_error(self):
        with tempfile.NamedTemporaryFile("w", suffix=".py", delete=False) as tmp:
            tmp.write("def broken_syntax(\n    return 42\n")
            tmp_path = Path(tmp.name)
        try:
            is_valid, err = validate_syntax.validate_file(tmp_path)
            self.assertFalse(is_valid, "Expected syntax validation failure for broken Python")
            self.assertIn("SyntaxError", err)
        finally:
            if tmp_path.exists():
                tmp_path.unlink()

    def test_detects_json_syntax_error(self):
        with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False) as tmp:
            tmp.write('{"key": "value",}')  # Trailing comma is invalid JSON
            tmp_path = Path(tmp.name)
        try:
            is_valid, err = validate_syntax.validate_file(tmp_path)
            self.assertFalse(is_valid, "Expected syntax validation failure for broken JSON")
            self.assertIn("SyntaxError", err)
        finally:
            if tmp_path.exists():
                tmp_path.unlink()

    def test_valid_file_passes_syntax_check(self):
        with tempfile.NamedTemporaryFile("w", suffix=".py", delete=False) as tmp:
            tmp.write("def valid_function():\n    return 42\n")
            tmp_path = Path(tmp.name)
        try:
            is_valid, err = validate_syntax.validate_file(tmp_path)
            self.assertTrue(is_valid, f"Expected valid syntax, got: {err}")
            self.assertEqual(err, "")
        finally:
            if tmp_path.exists():
                tmp_path.unlink()


if __name__ == "__main__":
    unittest.main()
