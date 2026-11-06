#!/usr/bin/env python3
"""OpenInference span mappers for the Arize Phoenix exporter.

Pure functions: SQLite row dictionaries in, canonical OTLP span dictionaries out.
No database access and no network calls live here.
"""
import hashlib
import json
from typing import Any, Dict, List, Optional

VALID_HEALING_TIERS = {
    "tier1_transparent", "tier2_diagnostic", "tier3_escalation", "tier3_human",
    "L1_TRANSPARENT", "L2_DIAGNOSTIC", "BREAKER_TRIPPED",
}
VALID_HEALING_STATUSES = {"healed", "repaired", "unresolved", "failed", "pending", "attempted", "escalated"}


def _to_trace_id(session_id: str) -> str:
    """Normalize session_id to strict 32-character lowercase hex traceId."""
    if not session_id: return "1" * 32
    cleaned = str(session_id).replace("-", "").strip().lower()
    if len(cleaned) == 32 and all(c in "0123456789abcdef" for c in cleaned): res = cleaned
    elif 0 < len(cleaned) < 32 and all(c in "0123456789abcdef" for c in cleaned): res = cleaned.zfill(32)
    else: res = hashlib.md5(str(session_id).encode("utf-8")).hexdigest()
    return "1" * 32 if res == "0" * 32 else res


def _to_span_id(exec_id: str) -> str:
    """Normalize exec_id to strict 16-character lowercase hex spanId."""
    if not exec_id: return "1" * 16
    cleaned = str(exec_id).replace("-", "").strip().lower()
    if len(cleaned) == 16 and all(c in "0123456789abcdef" for c in cleaned): res = cleaned
    elif 0 < len(cleaned) < 16 and all(c in "0123456789abcdef" for c in cleaned): res = cleaned.zfill(16)
    else: res = hashlib.sha256(str(exec_id).encode("utf-8")).hexdigest()[:16]
    return "1" * 16 if res == "0" * 16 else res


def _root_span_id(session_id: str) -> str:
    """Deterministic spanId for the synthetic per-session root AGENT span."""
    return _to_span_id(f"{session_id}:root")


class OTLPAttributeList(list):
    """List of OTLP KeyValue dicts with dict-compatible lookup methods."""
    def __init__(self, items: Optional[List[Dict[str, Any]]] = None, dict_repr: Optional[Dict[str, Any]] = None):
        super().__init__(items or [])
        self._dict = dict(dict_repr or {})

    def get(self, k: str, default: Any = None) -> Any: return self._dict.get(k, default)
    def __contains__(self, k: Any) -> bool: return k in self._dict
    def __getitem__(self, k: Any) -> Any: return self._dict[k] if isinstance(k, str) else super().__getitem__(k)
    def keys(self): return self._dict.keys()
    def values(self): return self._dict.values()
    def items(self): return self._dict.items()


def _build_otlp_attributes(attrs_dict: Dict[str, Any]) -> OTLPAttributeList:
    otlp_items = [{"key": k, "value": {"stringValue": str(v)}} for k, v in attrs_dict.items()]
    return OTLPAttributeList(otlp_items, attrs_dict)


def _make_span(
    name: str,
    trace_id: str,
    span_id: str,
    start_time: float,
    end_time: float,
    attrs_dict: Dict[str, Any],
    is_ok: bool = True,
    status_message: Optional[str] = None,
    parent_span_id: Optional[str] = None,
) -> Dict[str, Any]:
    """Assemble a canonical OTLP span dict with deterministic ids and parent link."""
    start_nano, end_nano = int(start_time * 1e9), int(max(end_time, start_time) * 1e9)
    status_obj: Dict[str, Any] = {"code": 1 if is_ok else 2}
    if not is_ok and status_message:
        status_obj["message"] = str(status_message)
    span: Dict[str, Any] = {
        "name": name, "traceId": trace_id, "spanId": span_id,
        "trace_id": trace_id, "span_id": span_id,
        "context": {"trace_id": trace_id, "span_id": span_id},
        "attributes": _build_otlp_attributes(attrs_dict),
        "startTimeUnixNano": start_nano, "endTimeUnixNano": end_nano,
        "start_time_unix_nano": start_nano, "end_time_unix_nano": end_nano,
        "status": status_obj,
    }
    if parent_span_id:
        span["parentSpanId"] = span["parent_span_id"] = parent_span_id
    return span


def map_tool_execution_to_openinference_span(row_dict: Dict[str, Any]) -> Dict[str, Any]:
    """Map SQLite row into OpenInference span with enriched attributes and UI naming."""
    row = dict(row_dict)
    exec_id, session_id = str(row.get("execution_id", "")), str(row.get("session_id", ""))
    raw_tool = str(row.get("tool_name", "unknown_tool") or "unknown_tool")
    is_ok = str(row.get("status", "ok")).lower() in ("ok", "success")

    healing_tier = row.get("healing.tier") or row.get("healing_tier") or row.get("tier")
    agent_role = (
        row.get("agent.name") or row.get("agent_role") or row.get("agent_name")
        or row.get("agent.role") or row.get("subagent_role") or row.get("sender_role")
    )
    span_kind_raw = str(row.get("openinference.span.kind") or row.get("span_kind") or row.get("kind") or "").upper()
    tier_str = str(healing_tier or "")
    tier_lower = tier_str.lower()
    strategy = str(row.get("healing.strategy") or row.get("strategy") or row.get("healing_strategy") or "").strip()
    target_tool = str(row.get("target_tool") or (raw_tool if raw_tool not in ("auto_heal", "unknown_tool") else "")).strip()

    is_healing = bool(healing_tier or row.get("is_auto_heal") or row.get("auto_heal") or strategy)
    is_breaker = bool(
        row.get("is_circuit_breaker") or row.get("circuit_breaker")
        or "breaker" in str(raw_tool).lower() or "breaker" in str(row.get("event") or "").lower()
        or healing_tier == "BREAKER_TRIPPED"
    )
    heal_status_val = str(row.get("healing.status") or row.get("healing_status") or "").lower()
    is_healed = is_healing and heal_status_val in ("healed", "repaired", "ok", "success")

    # Determine kind
    if span_kind_raw:
        span_kind = span_kind_raw
    elif is_breaker:
        span_kind = "GUARDRAIL"
    elif span_kind_raw == "AGENT" or (agent_role and (not row.get("tool_name") or raw_tool in ("agent", "unknown_tool"))):
        span_kind = "AGENT"
    else:
        span_kind = "TOOL"

    # 1. UI-readable name format:
    if is_breaker:
        name = f"CircuitBreaker: {target_tool or raw_tool} [TRIPPED]"
    elif is_healing:
        if "tier1" in tier_lower or "l1" in tier_lower: t_label = "Tier1 (Emoji & Chatter Strip)"
        elif "tier2" in tier_lower or "l2" in tier_lower: t_label = "Tier2 (Schema Repair)"
        elif "tier3" in tier_lower or "l3" in tier_lower: t_label = "Tier3 (Escalation)"
        else: t_label = tier_str or strategy
        suffix = f" -> {target_tool}" if target_tool else ""
        name = f"AutoHeal: {t_label}{suffix}" if t_label else f"AutoHeal{suffix or ''}"
    elif span_kind == "AGENT" or (agent_role and (not row.get("tool_name") or raw_tool in ("agent", "unknown_tool"))):
        name = f"Agent: {agent_role or 'agent'}"
    else:
        clean_name = raw_tool
        for p in ("Tool: ", "tool:", "Tool:"):
            if clean_name.startswith(p): clean_name = clean_name[len(p):].strip(); break
        name = f"Tool: {clean_name}" if is_ok else f"Tool: {clean_name} [FAILED]"

    attrs_dict: Dict[str, Any] = {
        "openinference.span.kind": span_kind, "tool.name": raw_tool,
        "session.id": session_id, "status.code": "OK" if (is_ok or is_healed) else "ERROR",
    }
    if agent_role: attrs_dict["agent.name"] = attrs_dict["agent_role"] = attrs_dict["agent.role"] = str(agent_role)

    # Legible input preview
    input_val = (
        row.get("input.value") or row.get("input_value") or row.get("raw_input")
        or row.get("args_preview") or row.get("tool.parameters") or row.get("prompt") or row.get("question")
    )
    if input_val is not None: attrs_dict["input.value"] = attrs_dict["tool.parameters"] = str(input_val)

    # Legible output preview / status
    output_val = (
        row.get("output.value") or row.get("output_value") or row.get("healed_result") or row.get("output")
        or row.get("result") or (f"error: {row['error_message']}" if (not is_ok and not is_healed and row.get("error_message")) else None)
        or row.get("status") or ("OK" if (is_ok or is_healed) else "ERROR")
    )
    attrs_dict["output.value"] = str(output_val)

    # Error attributes & summary
    err_type = row.get("error_type") or row.get("error.type")
    err_msg = row.get("error_message") or row.get("error.message")
    if err_type is not None: attrs_dict["error.type"] = str(err_type)
    elif not is_ok and not is_healed: attrs_dict["error.type"] = "Error"
    if err_msg is not None:
        attrs_dict["error.message"] = str(err_msg)
        attrs_dict["error.summary"] = str(err_msg).strip().splitlines()[0][:120]
    elif row.get("error.summary"):
        attrs_dict["error.summary"] = str(row["error.summary"])
    if row.get("exit_code") is not None: attrs_dict["tool.exit_code"] = row["exit_code"]

    # Auto-healing attributes
    if healing_tier: attrs_dict["healing.tier"] = str(healing_tier)
    if strategy: attrs_dict["healing.strategy"] = strategy
    heal_status = row.get("healing.status") or row.get("healing_status") or (row.get("status") if is_healing else None)
    if heal_status is not None: attrs_dict["healing.status"] = str(heal_status)
    remediation = (
        row.get("healing.remediation_hint") or row.get("healing_remediation_hint")
        or row.get("remediation_hint") or row.get("remediation")
    )
    if remediation is not None:
        attrs_dict["healing.remediation_hint"] = attrs_dict["remediation_hint"] = str(remediation)

    otlp_items = [{"key": k, "value": {"stringValue": str(v)}} for k, v in attrs_dict.items()]
    attrs = OTLPAttributeList(otlp_items, attrs_dict)

    created_at, dur_ms = float(row.get("created_at", 0.0) or 0.0), float(row.get("duration_ms", 0.0) or 0.0)
    trace_id, span_id = _to_trace_id(session_id), _to_span_id(exec_id)
    start_nano, end_nano = int(created_at * 1e9), int((created_at + (dur_ms / 1000.0)) * 1e9)
    effective_ok = is_ok or is_healed
    status_obj: Dict[str, Any] = {"code": 1 if effective_ok else 2}
    if not effective_ok and err_msg: status_obj["message"] = str(err_msg)

    res: Dict[str, Any] = {
        "name": name, "traceId": trace_id, "spanId": span_id, "trace_id": trace_id, "span_id": span_id,
        "context": {"trace_id": trace_id, "span_id": span_id}, "attributes": attrs,
        "startTimeUnixNano": start_nano, "endTimeUnixNano": end_nano,
        "start_time_unix_nano": start_nano, "end_time_unix_nano": end_nano, "status": status_obj,
    }
    if row.get("parent_span_id"):
        res["parentSpanId"] = res["parent_span_id"] = _to_span_id(str(row["parent_span_id"]))
    return res


def map_auto_healing_event_attributes(row_dict: Dict[str, Any]) -> Dict[str, Any]:
    """Map auto-healing event dictionary to OpenInference / OpenTelemetry span attributes."""
    tier, status = row_dict.get("tier"), row_dict.get("status")
    if tier not in VALID_HEALING_TIERS: raise ValueError(f"Invalid auto-healing tier: {tier}")
    if status not in VALID_HEALING_STATUSES: raise ValueError(f"Invalid auto-healing status: {status}")
    attrs: Dict[str, Any] = {"healing.tier": str(tier), "healing.status": str(status)}
    for k, ak in (("signature", "error.signature"), ("cycle_id", "healing.cycle_id"), ("session_id", "session.id")):
        if row_dict.get(k) is not None: attrs[ak] = str(row_dict[k])
    remediation = (
        row_dict.get("remediation") or row_dict.get("remediation_hint")
        or row_dict.get("healing.remediation_hint") or row_dict.get("healing_remediation_hint")
    )
    if remediation is not None:
        attrs["remediation_hint"] = attrs["healing.remediation_hint"] = str(remediation)
    if row_dict.get("error_type") is not None: attrs["error.type"] = str(row_dict["error_type"])
    if row_dict.get("error_message") is not None: attrs["error.message"] = str(row_dict["error_message"])
    return attrs


def map_session_root_span(
    session_id: str,
    parent_role: str = "orchestrator",
    start_time: float = 0.0,
    end_time: float = 0.0,
) -> Dict[str, Any]:
    """Map a session into a root AGENT span so the tree has an explicit root."""
    role = str(parent_role or "orchestrator")
    attrs = {
        "openinference.span.kind": "AGENT", "agent.name": role, "agent.role": role,
        "session.id": str(session_id), "status.code": "OK",
        "input.value": str(session_id), "output.value": f"session {session_id}",
        "graph.node.id": _root_span_id(session_id), "graph.node.name": role,
    }
    return _make_span(
        name=f"Agent: {role}", trace_id=_to_trace_id(session_id), span_id=_root_span_id(session_id),
        start_time=start_time, end_time=end_time, attrs_dict=attrs,
    )


def map_agent_span_to_openinference_span(
    row_dict: Dict[str, Any],
    parent_span_id: Optional[str] = None,
) -> Dict[str, Any]:
    """Map a harness.db agent_spans row into an OpenInference AGENT span."""
    row = dict(row_dict)
    session_id = str(row.get("session_id") or "")
    agent_role = str(row.get("agent_role") or "agent")
    parent_role = str(row.get("parent_role") or "")
    span_id = _to_span_id(str(row.get("span_id") or f"{session_id}:{agent_role}"))
    raw_status = str(row.get("status") or "running").lower()
    is_ok = raw_status not in ("failed", "error", "cancelled", "timeout")
    started_at = float(row.get("started_at") or 0.0)
    duration_ms = float(row.get("duration_ms") or 0.0)
    updated_at = float(row.get("updated_at") or 0.0)
    end_time = started_at + (duration_ms / 1000.0) if duration_ms > 0 else max(updated_at, started_at)

    attrs: Dict[str, Any] = {
        "openinference.span.kind": "AGENT", "agent.name": agent_role, "agent.role": agent_role,
        "agent.status": raw_status, "session.id": session_id,
        "status.code": "OK" if is_ok else "ERROR",
        "input.value": str(row.get("prompt_preview") or ""),
        "output.value": str(row.get("response_preview") or raw_status),
        "graph.node.id": span_id, "graph.node.name": agent_role,
    }
    if parent_role:
        attrs["agent.parent_role"] = attrs["agent.parent"] = parent_role
    if parent_span_id:
        attrs["graph.node.parent_id"] = parent_span_id
    est_tokens = row.get("est_tokens")
    if est_tokens not in (None, ""):
        attrs["metadata"] = json.dumps({"est_tokens": int(est_tokens)})
    return _make_span(
        name=f"Agent: {agent_role}", trace_id=_to_trace_id(session_id), span_id=span_id,
        start_time=started_at, end_time=end_time, attrs_dict=attrs,
        is_ok=is_ok, status_message=raw_status, parent_span_id=parent_span_id,
    )


def map_gate_denial_to_openinference_span(
    row_dict: Dict[str, Any],
    parent_span_id: Optional[str] = None,
) -> Dict[str, Any]:
    """Map a denied tool_invocations row into a GUARDRAIL span (visible as ERROR)."""
    row = dict(row_dict)
    session_id = str(row.get("session_id") or "")
    tool_name = str(row.get("tool_name") or "unknown_tool")
    risk_tier = str(row.get("risk_tier") or "unknown")
    decision = str(row.get("decision") or "deny")
    invocation_id = str(row.get("invocation_id") or f"{session_id}:{tool_name}:{row.get('created_at')}")
    created_at = float(row.get("created_at") or 0.0)
    span_id = _to_span_id(invocation_id)
    attrs: Dict[str, Any] = {
        "openinference.span.kind": "GUARDRAIL", "guardrail.decision": decision,
        "guardrail.risk_tier": risk_tier, "tool.name": tool_name, "session.id": session_id,
        "status.code": "ERROR", "input.value": json.dumps({
            "tool_name": tool_name, "risk_tier": risk_tier,
            "decision": decision, "args_hash": str(row.get("args_hash") or ""),
        }), "output.value": f"{decision} by {risk_tier} risk tier",
        "graph.node.id": span_id, "graph.node.name": f"DENY {tool_name}",
    }
    if parent_span_id:
        attrs["graph.node.parent_id"] = parent_span_id
    return _make_span(
        name=f"Guardrail: DENY {tool_name} [{risk_tier}]", trace_id=_to_trace_id(session_id),
        span_id=span_id, start_time=created_at, end_time=created_at, attrs_dict=attrs,
        is_ok=False, status_message=f"{decision} by {risk_tier} risk tier",
        parent_span_id=parent_span_id,
    )


def map_hitl_approval_to_openinference_span(
    row_dict: Dict[str, Any],
    session_id: Optional[str] = None,
    parent_span_id: Optional[str] = None,
) -> Dict[str, Any]:
    """Map a hitl_approvals row into a GUARDRAIL span with human approval latency."""
    row = dict(row_dict)
    token = str(row.get("token") or "")
    command_hash = str(row.get("command_hash") or "")
    approved_by = str(row.get("approved_by") or "unknown")
    created_at = float(row.get("created_at") or 0.0)
    consumed_at = row.get("consumed_at")
    consumed = float(consumed_at) if consumed_at not in (None, "") else None
    effective_session = str(session_id or "hitl-approvals")
    wait_seconds = (consumed - created_at) if consumed is not None else None
    span_id = _to_span_id(token or f"{command_hash}:{created_at}")
    status_label = "consumed" if consumed is not None else "pending"
    attrs: Dict[str, Any] = {
        "openinference.span.kind": "GUARDRAIL", "guardrail.decision": "hitl",
        "hitl.approved_by": approved_by, "hitl.command_hash": command_hash,
        "hitl.status": status_label, "session.id": effective_session,
        "status.code": "OK",
        "input.value": command_hash,
        "output.value": (
            f"approved by {approved_by} after {wait_seconds:.1f}s"
            if wait_seconds is not None else "awaiting human approval"
        ),
        "graph.node.id": span_id, "graph.node.name": "HITL approval",
    }
    if wait_seconds is not None:
        attrs["hitl.wait_seconds"] = wait_seconds
        attrs["hitl.wait_minutes"] = round(wait_seconds / 60.0, 2)
    if parent_span_id:
        attrs["graph.node.parent_id"] = parent_span_id
    return _make_span(
        name=f"HITL: {approved_by}" + (" [PENDING]" if consumed is None else ""),
        trace_id=_to_trace_id(effective_session), span_id=span_id,
        start_time=created_at, end_time=consumed if consumed is not None else created_at,
        attrs_dict=attrs, is_ok=True, parent_span_id=parent_span_id,
    )
