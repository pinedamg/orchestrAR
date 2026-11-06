#!/usr/bin/env python3
"""Semantic Circuit Breaker for agent loop prevention."""
import hashlib, json, re, sys, time, uuid
from pathlib import Path
from typing import Any, Dict, Optional
from telemetry_manager import HarnessTelemetryManager, emit_telemetry

class SemanticCircuitBreaker:
    """Normalizes prompt variations and halts repetitive failure loops via sliding window telemetry."""

    def __init__(self, db_path: Optional[Path | str] = None, max_consecutive_failures: int = 2):
        self.manager = HarnessTelemetryManager(db_path=db_path)
        self.max_consecutive_failures = max_consecutive_failures

    def compute_normalized_hash(self, prompt: str) -> str:
        t = str(prompt).lower()
        t = re.sub(r"\[timestamp:[^\]]*\]", " ", t)
        t = re.sub(r"\d{4}-\d{2}-\d{2}[t\s]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:z|[+-]\d{2}:?\d{2})?", " ", t)
        t = re.sub(r"/(?:tmp|var|private)/[^\s]+", " ", t)
        t = re.sub(r"[^\w\s]", " ", t)
        t = re.sub(r"\s+", " ", t).strip()
        return hashlib.sha256(t.encode("utf-8")).hexdigest()

    def record_and_evaluate(self, session_id: str, prompt: str, success: bool = False, window_seconds: float = 300.0) -> Dict[str, Any]:
        norm_hash = self.compute_normalized_hash(prompt)
        now = time.time()
        conn = self.manager.get_connection()
        try:
            with conn:
                if success:
                    conn.execute("DELETE FROM circuit_breaker_attempts WHERE session_id = ? AND normalized_hash = ?;", (session_id, norm_hash))
                    return {"allowed": True, "tripped": False}

                cutoff = now - window_seconds
                row = conn.execute(
                    "SELECT COUNT(*) FROM circuit_breaker_attempts WHERE session_id = ? AND normalized_hash = ? AND created_at >= ?;",
                    (session_id, norm_hash, cutoff),
                ).fetchone()
                prior_count = row[0] if row else 0

                if prior_count >= self.max_consecutive_failures:
                    ev_id = uuid.uuid4().hex
                    conn.execute("""
                        INSERT INTO circuit_breaker_events (
                            event_id, session_id, breaker_type, signature, trigger_count,
                            window_seconds, action_taken, created_at, normalized_hash
                        ) VALUES (?, ?, 'repetitive_prompt', ?, ?, ?, 'tripped', ?, ?);
                    """, (ev_id, session_id, norm_hash, prior_count + 1, window_seconds, now, norm_hash))
                    emit_telemetry("circuit_breaker_trip", {"session_id": session_id, "signature": norm_hash}, status="tripped")
                    return {
                        "allowed": False,
                        "tripped": True,
                        "reason": f"Circuit breaker tripped: repeated failures ({prior_count + 1} >= {self.max_consecutive_failures}) on identical prompt.",
                    }

                att_id = uuid.uuid4().hex
                conn.execute("INSERT INTO circuit_breaker_attempts VALUES (?, ?, ?, 0, ?);", (att_id, session_id, norm_hash, now))
                return {"allowed": True, "tripped": False}
        except Exception as err:
            sys.stderr.write(f"[circuit_breaker] Eval notice: {err}\n")
            return {"allowed": True, "tripped": False}
        finally:
            conn.close()
