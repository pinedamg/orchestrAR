#!/usr/bin/env python3
"""Unit and integration tests for EPIC-4 Prefix Cache & Telemetry Migration (TDD RED)."""

import re
import shutil
import sqlite3
import sys
import tempfile
import time
import unittest
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for d in (REPO_ROOT, SCRIPTS_DIR):
    if str(d) not in sys.path:
        sys.path.insert(0, str(d))

from telemetry_manager import HarnessTelemetryManager

try:
    from prefix_cache import (
        CanonicalPromptFrame,
        PrefixCacheManager,
        compute_prefix_fingerprint,
    )
except ImportError:
    CanonicalPromptFrame = None
    PrefixCacheManager = None
    compute_prefix_fingerprint = None


class TestCanonicalPromptFrame(unittest.TestCase):
    """Validates volatile token stripping and canonical framing."""

    def test_strips_volatile_tokens_from_static_sections(self):
        self.assertIsNotNone(CanonicalPromptFrame, "scripts/prefix_cache.py not implemented")
        static_a = (
            "Role: orchestrar. Law 1: Single TUI Owner.\n"
            "Generated at 2026-11-15T12:00:00Z [timestamp: 1763208000]\n"
            "Trace UUID: 550e8400-e29b-41d4-a716-446655440000\n"
            "Scratch: /tmp/run_123/out.log and /var/log/agent_a.log"
        )
        static_b = (
            "Role: orchestrar. Law 1: Single TUI Owner.\n"
            "Generated at 2026-12-01T08:30:45Z [timestamp: 1764577845]\n"
            "Trace UUID: 123e4567-e89b-12d3-a456-426614174000\n"
            "Scratch: /tmp/run_999/other.log and /var/tmp/agent_b.log"
        )
        frame_a = CanonicalPromptFrame(static_sections=static_a, dynamic_sections={"turn": 1})
        frame_b = CanonicalPromptFrame(static_sections=static_b, dynamic_sections={"turn": 2})

        self.assertEqual(frame_a.prefix_hash, frame_b.prefix_hash)
        self.assertRegex(frame_a.prefix_hash, r"^[0-9a-f]{64}$")

    def test_preserves_dynamic_sections_and_format_prompt(self):
        self.assertIsNotNone(CanonicalPromptFrame, "scripts/prefix_cache.py not implemented")
        static = {"role": "orchestrar", "rules": ["Law 1", "Law 7"]}
        dynamic = {"session_id": "sess-42", "turn_index": 3, "query": "Run unit tests"}
        frame = CanonicalPromptFrame(static_sections=static, dynamic_sections=dynamic)

        self.assertEqual(frame.dynamic_sections, dynamic)
        prompt = frame.format_prompt()
        self.assertIsInstance(prompt, str)
        self.assertIn("orchestrar", prompt)
        self.assertIn("Law 1", prompt)
        self.assertIn("Run unit tests", prompt)


class TestComputePrefixFingerprint(unittest.TestCase):
    """Validates deterministic SHA-256 prefix fingerprinting."""

    def test_sha256_format_dict_key_order_and_crlf(self):
        self.assertIsNotNone(compute_prefix_fingerprint, "compute_prefix_fingerprint not implemented")
        digest_a = compute_prefix_fingerprint({"b": 2, "a": {"y": 20, "x": 10}})
        digest_b = compute_prefix_fingerprint({"a": {"x": 10, "y": 20}, "b": 2})
        self.assertIsNotNone(re.fullmatch(r"[0-9a-f]{64}", digest_a))
        self.assertEqual(digest_a, digest_b)

        str_crlf = compute_prefix_fingerprint("line1\r\nline2\r\n")
        str_lf = compute_prefix_fingerprint("line1\nline2\n")
        self.assertEqual(str_crlf, str_lf)


class TestPrefixCacheManager(unittest.TestCase):
    """Validates WAL-backed prefix cache hit/miss lifecycle, metrics, and TTL."""

    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.db_path = Path(self.temp_dir) / "prefix_cache.db"

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def test_ten_turn_session_achieves_ninety_percent_hit_ratio(self):
        self.assertIsNotNone(PrefixCacheManager, "PrefixCacheManager not implemented")
        mgr = PrefixCacheManager(db_path=self.db_path, ttl_seconds=3600.0)
        static = {
            "constitution": "You are orchestrar operating under the 8 Laws.",
            "tools": ["read_file", "run_command", "write_file"],
        }
        first = mgr.frame_and_evaluate(
            session_id="sess-epic4",
            role="orchestrar",
            static_sections=static,
            dynamic_sections={"turn": 1, "query": "Inspect step 1"},
        )
        self.assertFalse(first["cache_hit"])
        self.assertGreater(first["prefix_tokens_est"], 0)
        self.assertIn("formatted_prompt", first)

        for turn in range(2, 11):
            res = mgr.frame_and_evaluate(
                session_id="sess-epic4",
                role="orchestrar",
                static_sections=static,
                dynamic_sections={"turn": turn, "query": f"Inspect step {turn}"},
            )
            self.assertTrue(res["cache_hit"], f"Expected cache hit on turn {turn}")
            self.assertEqual(res["prefix_hash"], first["prefix_hash"])

        metrics = mgr.get_metrics(session_id="sess-epic4")
        self.assertEqual(metrics["total_requests"], 10)
        self.assertEqual(metrics["cache_hits"], 9)
        self.assertEqual(metrics["cache_misses"], 1)
        self.assertAlmostEqual(metrics["hit_ratio"], 90.0, places=2)
        self.assertGreaterEqual(metrics["hit_ratio"], 75.0)
        self.assertGreater(metrics["cached_token_ratio"], 0.0)

    def test_ttl_expiration_triggers_miss(self):
        self.assertIsNotNone(PrefixCacheManager, "PrefixCacheManager not implemented")
        mgr = PrefixCacheManager(db_path=self.db_path, ttl_seconds=0.05)
        static = "Static system prompt for TTL verification."

        r1 = mgr.frame_and_evaluate("sess-ttl", "orchestrar", static, "turn 1")
        r2 = mgr.frame_and_evaluate("sess-ttl", "orchestrar", static, "turn 2")
        self.assertFalse(r1["cache_hit"])
        self.assertTrue(r2["cache_hit"])

        time.sleep(0.08)
        r3 = mgr.frame_and_evaluate("sess-ttl", "orchestrar", static, "turn 3")
        self.assertFalse(r3["cache_hit"])


class TestTelemetryEpic4Migration(unittest.TestCase):
    """Validates EPIC-4 schema additions, idempotent migration, and ring pruning."""

    def setUp(self):
        self.temp_dir = tempfile.mkdtemp()
        self.db_path = Path(self.temp_dir) / "legacy_telemetry.db"

    def tearDown(self):
        shutil.rmtree(self.temp_dir, ignore_errors=True)

    def test_legacy_migration_idempotency_and_prefix_cache_ring_prune(self):
        conn = sqlite3.connect(str(self.db_path))
        try:
            with conn:
                conn.execute("""
                    CREATE TABLE circuit_breaker_attempts (
                        id TEXT PRIMARY KEY,
                        session_id TEXT NOT NULL,
                        normalized_hash TEXT NOT NULL,
                        success INTEGER NOT NULL DEFAULT 0,
                        created_at REAL NOT NULL
                    );
                """)
        finally:
            conn.close()

        # Instantiate twice to confirm idempotent PRAGMA table_info migration
        HarnessTelemetryManager(db_path=self.db_path)
        manager = HarnessTelemetryManager(db_path=self.db_path)

        conn = manager.get_connection()
        try:
            cols = {row[1] for row in conn.execute("PRAGMA table_info(circuit_breaker_attempts);").fetchall()}
            for required_col in ("state_digest", "tool_sig", "prompt_text"):
                self.assertIn(required_col, cols)

            tables = {row[0] for row in conn.execute("SELECT name FROM sqlite_master WHERE type='table';").fetchall()}
            self.assertIn("prefix_cache_events", tables)

            with conn:
                for i in range(6):
                    conn.execute(
                        """
                        INSERT INTO prefix_cache_events (
                            event_id, session_id, role, prefix_hash, cache_hit,
                            prefix_tokens_est, suffix_tokens_est, created_at
                        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?);
                        """,
                        (f"ev-{i}", "sess-prune", "orchestrar", "h1", 1, 100, 20, 1000.0 + i),
                    )
        finally:
            conn.close()

        manager.ring_prune(max_events=3)
        conn = manager.get_connection()
        try:
            count = conn.execute("SELECT COUNT(*) FROM prefix_cache_events;").fetchone()[0]
            self.assertEqual(count, 3)
        finally:
            conn.close()


if __name__ == "__main__":
    unittest.main()
