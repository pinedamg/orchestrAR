#!/usr/bin/env python3
"""Semantic Circuit Breaker for agent loop prevention."""

import hashlib, json, re, sys, time, uuid
from pathlib import Path
from typing import Any, Dict, List, Optional
from telemetry_manager import HarnessTelemetryManager, emit_telemetry

_SIMILARITY_THRESHOLD = 0.80


def _normalize_prompt_text(text: str) -> str:
    t = str(text).lower()
    t = re.sub(r"\[timestamp:[^\]]*\]", " ", t)
    t = re.sub(r"\d{4}-\d{2}-\d{2}[t\s]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:z|[+-]\d{2}:?\d{2})?", " ", t)
    t = re.sub(r"/(?:tmp|var|private)/[^\s]+", " ", t)
    t = re.sub(r"[^\w\s]", " ", t)
    return re.sub(r"\s+", " ", t).strip()


def compute_shingle_similarity(a: str, b: str, k: int = 3) -> float:
    """Computes pure-Python k-shingle Jaccard similarity between normalized strings."""
    na, nb = _normalize_prompt_text(a), _normalize_prompt_text(b)
    if not na and not nb:
        return 1.0
    if not na or not nb:
        return 0.0
    wa, wb = na.split(), nb.split()
    if len(wa) >= k and len(wb) >= k:
        sa = {tuple(wa[i : i + k]) for i in range(len(wa) - k + 1)}
        sb = {tuple(wb[i : i + k]) for i in range(len(wb) - k + 1)}
    elif len(na) >= k and len(nb) >= k:
        sa = {na[i : i + k] for i in range(len(na) - k + 1)}
        sb = {nb[i : i + k] for i in range(len(nb) - k + 1)}
    else:
        sa, sb = {na}, {nb}
    union = sa | sb
    return (len(sa & sb) / len(union)) if union else 1.0


class SemanticCircuitBreaker:
    """Normalizes prompt variations and halts repetitive failure loops via sliding window telemetry."""

    def __init__(self, db_path: Optional[Path | str] = None, max_consecutive_failures: int = 2):
        self.manager = HarnessTelemetryManager(db_path=db_path)
        self.max_consecutive_failures = max_consecutive_failures

    @staticmethod
    def compute_shingle_similarity(a: str, b: str, k: int = 3) -> float:
        return compute_shingle_similarity(a, b, k=k)

    def compute_normalized_hash(self, prompt: str) -> str:
        return hashlib.sha256(_normalize_prompt_text(prompt).encode("utf-8")).hexdigest()

    def record_and_evaluate(self, session_id: str, prompt: str, success: bool = False, window_seconds: float = 300.0) -> Dict[str, Any]:
        norm_hash = self.compute_normalized_hash(prompt)
        now = time.time()
        conn = self.manager.get_connection()
        try:
            with conn:
                if success:
                    conn.execute(
                        "DELETE FROM circuit_breaker_attempts WHERE session_id = ? AND normalized_hash = ?;", (session_id, norm_hash)
                    )
                    return {"allowed": True, "tripped": False}

                cutoff = now - window_seconds
                row = conn.execute(
                    "SELECT COUNT(*) FROM circuit_breaker_attempts WHERE session_id = ? AND normalized_hash = ? AND created_at >= ?;",
                    (session_id, norm_hash, cutoff),
                ).fetchone()
                prior_count = row[0] if row else 0

                if prior_count >= self.max_consecutive_failures:
                    ev_id = uuid.uuid4().hex
                    conn.execute(
                        """
                        INSERT INTO circuit_breaker_events (
                            event_id, session_id, breaker_type, signature, trigger_count,
                            window_seconds, action_taken, created_at, normalized_hash
                        ) VALUES (?, ?, 'repetitive_prompt', ?, ?, ?, 'tripped', ?, ?);
                    """,
                        (ev_id, session_id, norm_hash, prior_count + 1, window_seconds, now, norm_hash),
                    )
                    emit_telemetry("circuit_breaker_trip", {"session_id": session_id, "signature": norm_hash}, status="tripped")
                    return {
                        "allowed": False,
                        "tripped": True,
                        "reason": f"Circuit breaker tripped: repeated failures ({prior_count + 1} >= {self.max_consecutive_failures}) on identical prompt.",
                    }

                att_id = uuid.uuid4().hex
                conn.execute(
                    "INSERT INTO circuit_breaker_attempts (id, session_id, normalized_hash, success, created_at) VALUES (?, ?, ?, 0, ?);",
                    (att_id, session_id, norm_hash, now),
                )
                return {"allowed": True, "tripped": False}
        except Exception as err:
            sys.stderr.write(f"[circuit_breaker] Eval notice: {err}\n")
            return {"allowed": True, "tripped": False}
        finally:
            conn.close()

    def _detect_trip(self, rows: List[Any], norm_hash: str, prompt: str, state_digest: str, tool_sig: str) -> Optional[Dict[str, Any]]:
        threshold = self.max_consecutive_failures
        rep_count = sum(1 for r in rows if r["normalized_hash"] == norm_hash)
        if rep_count >= threshold:
            return {"breaker_type": "repetitive_prompt", "signature": norm_hash, "similarity": 1.0, "trigger_count": rep_count + 1}
        if tool_sig:
            tool_count = sum(1 for r in rows if (r["tool_sig"] or "") == tool_sig)
            if tool_count >= threshold:
                return {"breaker_type": "redundant_tool_call", "signature": tool_sig, "similarity": 1.0, "trigger_count": tool_count + 1}
        if state_digest:
            same_state = [r for r in rows if (r["state_digest"] or "") == state_digest]
            if len(same_state) >= threshold:
                turns = [r["prompt_text"] or "" for r in same_state[-threshold:]] + [prompt]
                sims = [compute_shingle_similarity(turns[i], turns[i + 1], k=3) for i in range(len(turns) - 1)]
                if all(s >= _SIMILARITY_THRESHOLD for s in sims):
                    return {
                        "breaker_type": "semantic_non_convergence",
                        "signature": f"{state_digest}:{norm_hash[:16]}",
                        "similarity": round(min(sims), 4),
                        "trigger_count": len(same_state) + 1,
                    }
        return None

    def evaluate_progress(
        self,
        session_id: str,
        prompt: str,
        state_digest: str = "",
        tool_sig: str = "",
        window_seconds: float = 300.0,
    ) -> Dict[str, Any]:
        """Evaluates repetitive prompts, redundant tool calls, and semantic non-convergence across sliding window."""
        norm_hash = self.compute_normalized_hash(prompt)
        now = time.time()
        conn = self.manager.get_connection()
        try:
            with conn:
                rows = conn.execute(
                    """
                    SELECT normalized_hash, state_digest, tool_sig, prompt_text
                    FROM circuit_breaker_attempts
                    WHERE session_id = ? AND created_at >= ?
                    ORDER BY created_at ASC;
                    """,
                    (session_id, now - window_seconds),
                ).fetchall()
                trip = self._detect_trip(rows, norm_hash, prompt, state_digest, tool_sig)
                if trip:
                    b_type, sig = trip["breaker_type"], trip["signature"]
                    t_count, sim = trip["trigger_count"], trip["similarity"]
                    conn.execute(
                        """
                        INSERT INTO circuit_breaker_events (
                            event_id, session_id, breaker_type, signature, trigger_count,
                            window_seconds, action_taken, created_at, normalized_hash
                        ) VALUES (?, ?, ?, ?, ?, ?, 'tripped', ?, ?);
                        """,
                        (uuid.uuid4().hex, session_id, b_type, sig, t_count, window_seconds, now, norm_hash),
                    )
                    details = {
                        "state_digest": state_digest,
                        "tool_sig": tool_sig,
                        "similarity": sim,
                        "normalized_hash": norm_hash,
                        "trigger_count": t_count,
                    }
                    conn.execute(
                        "INSERT INTO dead_letter_spans (span_id, session_id, failure_code, details_json, created_at) VALUES (?, ?, ?, ?, ?);",
                        (uuid.uuid4().hex, session_id, b_type, json.dumps(details), now),
                    )
                    emit_telemetry(
                        "circuit_breaker_trip",
                        {"session_id": session_id, "breaker_type": b_type, "signature": sig, "similarity": sim},
                        status="tripped",
                    )
                    return {
                        "allowed": False,
                        "tripped": True,
                        "breaker_type": b_type,
                        "similarity": sim,
                        "reason": f"Circuit breaker tripped ({b_type}) at attempt {t_count}.",
                    }

                conn.execute(
                    """
                    INSERT INTO circuit_breaker_attempts (
                        id, session_id, normalized_hash, success, created_at, state_digest, tool_sig, prompt_text
                    ) VALUES (?, ?, ?, 0, ?, ?, ?, ?);
                    """,
                    (uuid.uuid4().hex, session_id, norm_hash, now, state_digest, tool_sig, prompt),
                )
                return {"allowed": True, "tripped": False, "breaker_type": None}
        except Exception as err:
            sys.stderr.write(f"[circuit_breaker] Eval notice: {err}\n")
            return {"allowed": True, "tripped": False, "breaker_type": None}
        finally:
            conn.close()
