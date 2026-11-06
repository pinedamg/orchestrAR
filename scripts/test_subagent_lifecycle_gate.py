#!/usr/bin/env python3
"""Wrapper redirecting to tests/test_subagent_lifecycle_gate.py."""
import sys
import unittest
from pathlib import Path

PROJECT_ROOT = Path(__file__).resolve().parent.parent
if str(PROJECT_ROOT) not in sys.path:
    sys.path.insert(0, str(PROJECT_ROOT))

from tests.test_subagent_lifecycle_gate import *  # noqa: F401, F403

if __name__ == "__main__":
    unittest.main()
