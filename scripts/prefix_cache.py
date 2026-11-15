#!/usr/bin/env python3
"""Canonical Prompt Framing and SQLite WAL Prefix KV Cache Manager (EPIC-4)."""

import hashlib
import json
import re
import sys
import time
import uuid
from pathlib import Path
from typing import Any, Dict, Optional

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from telemetry_manager import HarnessTelemetryManager, emit_telemetry

_ISO_TS_RE = re.compile(
    r"\b\d{4}-\d{2}-\d{2}[T\s]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?\b",
    re.IGNORECASE,
)
_BRACKET_TS_RE = re.compile(r"\[timestamp:[^\]]*\]", re.IGNORECASE)
_UUID_RE = re.compile(
    r"\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b",
    re.IGNORECASE,
)
_EPHEMERAL_PATH_RE = re.compile(r"/(?:private/)?(?:tmp|var)/[^\s\"']+")


def _strip_volatile_tokens(value: Any) -> Any:
    """Recursively strips timestamps, UUIDs, and ephemeral /tmp or /var paths."""
    if isinstance(value, str):
        text = value.replace("\r\n", "\n").replace("\r", "\n")
        text = _BRACKET_TS_RE.sub("<TS>", text)
        text = _ISO_TS_RE.sub("<ISO_TS>", text)
        text = _UUID_RE.sub("<UUID>", text)
        text = _EPHEMERAL_PATH_RE.sub("<TMP_PATH>", text)
        return text
    if isinstance(value, dict):
        return {k: _strip_volatile_tokens(v) for k, v in value.items()}
    if isinstance(value, list):
        return [_strip_volatile_tokens(item) for item in value]
    if isinstance(value, tuple):
        return [_strip_volatile_tokens(item) for item in value]
    return value


def _serialize_canonical(sections: Any) -> str:
    """Serializes dict/list/str deterministically for hashing and token estimation."""
    cleaned = _strip_volatile_tokens(sections)
    if isinstance(cleaned, str):
        return cleaned
    return json.dumps(cleaned, sort_keys=True, ensure_ascii=False, separators=(",", ":"))


def compute_prefix_fingerprint(static_sections: Any) -> str:
    """Computes deterministic SHA-256 hex fingerprint for canonical static prompt sections."""
    serialized = _serialize_canonical(static_sections)
    return hashlib.sha256(serialized.encode("utf-8")).hexdigest()


class CanonicalPromptFrame:
    """Splits immutable static prefix from volatile dynamic suffix for KV cache stability."""

    def __init__(self, static_sections: Any, dynamic_sections: Any):
        self.static_sections = static_sections
        self.dynamic_sections = dynamic_sections
        self.static_prefix = _serialize_canonical(static_sections)
        if isinstance(dynamic_sections, str):
            self.dynamic_suffix = dynamic_sections.replace("\r\n", "\n")
        else:
            self.dynamic_suffix = json.dumps(dynamic_sections, sort_keys=True, ensure_ascii=False)
        self.prefix_hash = hashlib.sha256(self.static_prefix.encode("utf-8")).hexdigest()

    def format_prompt(self) -> str:
        """Renders framed prompt with immutable prefix before dynamic turn suffix."""
        return f"{self.static_prefix}\n\n{self.dynamic_suffix}"


class PrefixCacheManager:
    """Tracks prefix KV cache hits/misses in SQLite WAL with configurable TTL."""

    def __init__(self, db_path: Optional[Path | str] = None, ttl_seconds: float = 3600.0):
        self.manager = HarnessTelemetryManager(db_path=db_path)
        self.ttl_seconds = float(ttl_seconds)

    def frame_and_evaluate(
        self,
        session_id: str,
        role: str,
        static_sections: Any,
        dynamic_sections: Any,
    ) -> Dict[str, Any]:
        """Frames prompt, evaluates TTL prefix cache hit/miss, and persists telemetry."""
        frame = CanonicalPromptFrame(static_sections=static_sections, dynamic_sections=dynamic_sections)
        now = time.time()
        cutoff = now - self.ttl_seconds
        prefix_tokens_est = max(1, len(frame.static_prefix) // 4)
        suffix_tokens_est = max(1, len(frame.dynamic_suffix) // 4)
        cache_hit = False
        hit_ratio = 0.0

        conn = self.manager.get_connection()
        try:
            with conn:
                existing = conn.execute(
                    """
                    SELECT 1 FROM prefix_cache_events
                    WHERE session_id = ? AND prefix_hash = ? AND created_at >= ?
                    LIMIT 1;
                    """,
                    (session_id, frame.prefix_hash, cutoff),
                ).fetchone()
                cache_hit = existing is not None
                conn.execute(
                    """
                    INSERT INTO prefix_cache_events (
                        event_id, session_id, role, prefix_hash, cache_hit,
                        prefix_tokens_est, suffix_tokens_est, created_at
                    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?);
                    """,
                    (
                        uuid.uuid4().hex,
                        session_id,
                        role,
                        frame.prefix_hash,
                        1 if cache_hit else 0,
                        prefix_tokens_est,
                        suffix_tokens_est,
                        now,
                    ),
                )
                agg = conn.execute(
                    "SELECT COUNT(*), COALESCE(SUM(cache_hit), 0) FROM prefix_cache_events WHERE session_id = ?;",
                    (session_id,),
                ).fetchone()
                total = int(agg[0]) if agg and agg[0] else 0
                hits = int(agg[1]) if agg and agg[1] else 0
                hit_ratio = round((hits / total) * 100.0, 2) if total > 0 else 0.0
        finally:
            conn.close()

        emit_telemetry(
            "prefix_cache_evaluated",
            {"session_id": session_id, "role": role, "prefix_hash": frame.prefix_hash, "cache_hit": cache_hit},
            status="hit" if cache_hit else "miss",
        )
        return {
            "prefix_hash": frame.prefix_hash,
            "cache_hit": cache_hit,
            "prefix_tokens_est": prefix_tokens_est,
            "suffix_tokens_est": suffix_tokens_est,
            "hit_ratio": hit_ratio,
            "formatted_prompt": frame.format_prompt(),
        }

    def get_metrics(self, session_id: Optional[str] = None) -> Dict[str, Any]:
        """Returns aggregate prefix cache hit/miss and cached token ratio metrics."""
        conn = self.manager.get_connection()
        try:
            where = "WHERE session_id = ?" if session_id is not None else ""
            params = (session_id,) if session_id is not None else ()
            row = conn.execute(
                f"""
                SELECT
                    COUNT(*) AS total_req,
                    COALESCE(SUM(cache_hit), 0) AS total_hits,
                    COALESCE(SUM(CASE WHEN cache_hit = 1 THEN prefix_tokens_est ELSE 0 END), 0) AS cached_tok,
                    COALESCE(SUM(prefix_tokens_est + suffix_tokens_est), 0) AS total_tok
                FROM prefix_cache_events {where};
                """,
                params,
            ).fetchone()
            total = int(row["total_req"] or 0)
            hits = int(row["total_hits"] or 0)
            misses = max(0, total - hits)
            cached_tok = int(row["cached_tok"] or 0)
            total_tok = int(row["total_tok"] or 0)
            return {
                "total_requests": total,
                "cache_hits": hits,
                "cache_misses": misses,
                "hit_ratio": round((hits / total) * 100.0, 2) if total > 0 else 0.0,
                "cached_token_ratio": round((cached_tok / total_tok) * 100.0, 2) if total_tok > 0 else 0.0,
            }
        finally:
            conn.close()
