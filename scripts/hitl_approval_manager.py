#!/usr/bin/env python3
"""HITL Approval Manager with TTL tokens and single-use validation."""
import hashlib, json, sys, time, uuid
from pathlib import Path
from typing import Optional, Tuple
from telemetry_manager import HarnessTelemetryManager, emit_telemetry

class HITLApprovalManager:
    """Manages strictly validated, single-use HITL approval tokens with TTL expiration."""

    def __init__(self, db_path: Optional[Path | str] = None, default_ttl_seconds: float = 60.0):
        self.manager = HarnessTelemetryManager(db_path=db_path)
        self.default_ttl_seconds = default_ttl_seconds

    def grant_approval(self, command: str, approver: str = "operator-hitl", ttl_seconds: Optional[float] = None, created_at: Optional[float] = None) -> str:
        cmd_hash = hashlib.sha256(command.strip().encode("utf-8")).hexdigest()
        token = f"hitl-tok-{uuid.uuid4().hex}"
        ttl = ttl_seconds if ttl_seconds is not None else self.default_ttl_seconds
        c_time = created_at if created_at is not None else time.time()
        exp_time = c_time + ttl
        conn = self.manager.get_connection()
        try:
            with conn:
                conn.execute(
                    "INSERT INTO hitl_approvals (token, command_hash, approved_by, approver, created_at, expires_at, consumed_at) VALUES (?, ?, ?, ?, ?, ?, NULL);",
                    (token, cmd_hash, approver, approver, c_time, exp_time),
                )
            emit_telemetry("hitl_approval_granted", {"token": token, "approver": approver}, status="ok")
            return token
        finally:
            conn.close()

    def is_command_approved(self, command: str, token: Optional[str] = None) -> bool:
        if not token:
            return False
        cmd_hash = hashlib.sha256(command.strip().encode("utf-8")).hexdigest()
        now = time.time()
        conn = self.manager.get_connection()
        try:
            row = conn.execute(
                "SELECT token FROM hitl_approvals WHERE token = ? AND command_hash = ? AND consumed_at IS NULL AND expires_at >= ?;",
                (token, cmd_hash, now),
            ).fetchone()
            return bool(row)
        finally:
            conn.close()

    def validate_and_consume(self, command: str, token: str) -> Tuple[bool, str]:
        if not token:
            return False, "Missing approval token"
        conn = self.manager.get_connection()
        try:
            with conn:
                row = conn.execute("SELECT * FROM hitl_approvals WHERE token = ?;", (token,)).fetchone()
                if not row:
                    return False, "Token not found"
                if row["consumed_at"] is not None:
                    return False, "Token already consumed"
                now = time.time()
                if now > row["expires_at"]:
                    return False, "Token expired"
                actual_hash = hashlib.sha256(command.strip().encode("utf-8")).hexdigest()
                if actual_hash != row["command_hash"]:
                    return False, "Command hash mismatch"
                conn.execute("UPDATE hitl_approvals SET consumed_at = ? WHERE token = ?;", (now, token))
            emit_telemetry("hitl_approval_consumed", {"token": token}, status="ok")
            return True, "Approval granted"
        finally:
            conn.close()
