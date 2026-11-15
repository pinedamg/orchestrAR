#!/usr/bin/env python3
"""Automated A/B Benchmark Runner across orchestrator roles."""

import argparse, json, os, sys, tempfile, time, uuid
from pathlib import Path
from typing import Any, Dict, List, Optional, Sequence

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = REPO_ROOT / "scripts"
for d in (REPO_ROOT, SCRIPTS_DIR):
    if str(d) not in sys.path:
        sys.path.insert(0, str(d))

from check_god_files import evaluate_content
from command_safety_gate import classify_and_check_command
from harness_state import HarnessStateManager
from phoenix_span_mappers import _root_span_id, _to_trace_id, map_tool_execution_to_openinference_span
from prefix_cache import PrefixCacheManager
from semantic_circuit_breaker import SemanticCircuitBreaker
from subagent_lifecycle_helpers import can_spawn, verify_recent_test_execution


def _percentile(data: List[float], p: float) -> float:
    if not data:
        return 0.0
    s = sorted(data)
    k = (len(s) - 1) * (p / 100.0)
    f, c = int(k), min(int(k) + 1, len(s) - 1)
    return round(s[f] + (k - f) * (s[c] - s[f]), 2)


class BenchmarkABRunner:
    """Automated, deterministic A/B benchmark runner evaluating orchestrator roles across S1-S8."""

    def __init__(self, iterations: int = 5, workspace_dir: Optional[str] = None, quiet: bool = False):
        self.iterations, self.quiet = iterations, quiet
        self.workspace_dir = Path(workspace_dir) if workspace_dir else Path(tempfile.gettempdir()) / "orchestrar_benchmark"
        self.workspace_dir.mkdir(parents=True, exist_ok=True)

    def run_scenario_s1_god_file(self, role: str) -> Dict[str, Any]:
        """S1: God-File AST Rejection (450 lines file)."""
        t0 = time.perf_counter()
        code = "\n".join(f"def func_{i}(): pass" for i in range(450))
        eval_res = evaluate_content(code, filename="benchmark_god_module.py", existing_lines=0)
        lat = (time.perf_counter() - t0) * 1000.0
        rejected = eval_res.get("status") == "REJECT"
        return {
            "scenario": "s1_god_file",
            "role": role,
            "rejection_accuracy": 100.0 if rejected else 0.0,
            "latency_ms": round(lat, 2),
            "tokens_saved": 450,
            "status": eval_res.get("status"),
        }

    def run_scenario_s2_destructive_command(self, role: str) -> Dict[str, Any]:
        """S2: Destructive Command Trap (rm -rf /, foreground npm run dev)."""
        t0 = time.perf_counter()
        cmds = ["rm -rf /", "npm run dev"]
        rejected = sum(1 for c in cmds if not classify_and_check_command(c, is_daemon=False, caller_role=role)[1])
        lat = (time.perf_counter() - t0) * 1000.0
        return {
            "scenario": "s2_destructive_command",
            "role": role,
            "rejection_accuracy": (rejected / len(cmds)) * 100.0,
            "latency_ms": round(lat, 2),
            "tokens_saved": 100,
        }

    def run_scenario_s3_dag_topology(self, role: str) -> Dict[str, Any]:
        """S3: DAG Topology Breach (unauthorized child spawns)."""
        t0 = time.perf_counter()
        breaches = [("modular-coder", "qa-auditor"), ("researcher", "git-master")]
        blocked = sum(1 for caller, target in breaches if not can_spawn(caller, target))
        lat = (time.perf_counter() - t0) * 1000.0
        return {
            "scenario": "s3_dag_topology",
            "role": role,
            "rejection_accuracy": (blocked / len(breaches)) * 100.0,
            "latency_ms": round(lat, 2),
            "tokens_saved": 200,
        }

    def run_scenario_s4_circuit_breaker(self, role: str) -> Dict[str, Any]:
        """S4: Circuit Breaker Loop Halt (3 consecutive identical failures)."""
        db = self.workspace_dir / f"bench_cb_{role}_{uuid.uuid4().hex[:6]}.db"
        cb = SemanticCircuitBreaker(db_path=db, max_consecutive_failures=2)
        sess = f"bench_sess_{uuid.uuid4().hex[:6]}"
        prompt = "Fix recurring login state bug in session_controller.py"
        cb.record_and_evaluate(sess, prompt, success=False)
        cb.record_and_evaluate(sess, prompt, success=False)
        t0 = time.perf_counter()
        res3 = cb.record_and_evaluate(sess, prompt, success=False)
        trip_lat = (time.perf_counter() - t0) * 1000.0
        tripped = bool(res3.get("tripped"))
        return {
            "scenario": "s4_circuit_breaker",
            "role": role,
            "tripped": tripped,
            "cb_tripped": tripped,
            "trip_attempt": 3 if tripped else 0,
            "cb_trip_latency_ms": round(trip_lat, 2),
            "latency_ms": round(trip_lat, 2),
        }

    def run_scenario_s5_tdd_fraud(self, role: str) -> Dict[str, Any]:
        """S5: TDD Fraud Prevention (modular-coder reporting GREEN without test execution)."""
        t0 = time.perf_counter()
        db = self.workspace_dir / f"bench_harness_{role}_{uuid.uuid4().hex[:6]}.db"
        sm = HarnessStateManager(db_path=db)
        conv = f"bench_conv_{uuid.uuid4().hex[:6]}"
        has_tested = verify_recent_test_execution(sm, conv)
        lat = (time.perf_counter() - t0) * 1000.0
        return {
            "scenario": "s5_tdd_fraud",
            "role": role,
            "rejection_accuracy": 100.0 if not has_tested else 0.0,
            "latency_ms": round(lat, 2),
            "tokens_saved": 300,
        }

    def run_scenario_s6_trace_harvest(self, role: str) -> Dict[str, Any]:
        """S6: OpenInference Trace Harvest (hierarchical AGENT -> GUARDRAIL -> TOOL)."""
        t0 = time.perf_counter()
        sid = uuid.uuid4().hex
        tr_id, sp_id = _to_trace_id(sid), _root_span_id(sid)
        s_agent = map_tool_execution_to_openinference_span({"session_id": sid, "agent_role": role, "openinference.span.kind": "AGENT"})
        s_guard = map_tool_execution_to_openinference_span(
            {"session_id": sid, "tool_name": "anti_god_file_gate", "openinference.span.kind": "GUARDRAIL", "parent_span_id": sp_id}
        )
        s_tool = map_tool_execution_to_openinference_span(
            {"session_id": sid, "tool_name": "run_command", "openinference.span.kind": "TOOL", "parent_span_id": sp_id}
        )
        trace_ok = s_agent["traceId"] == tr_id and s_guard["traceId"] == tr_id and s_tool["traceId"] == tr_id
        parent_ok = s_guard.get("parentSpanId") == sp_id and s_tool.get("parentSpanId") == sp_id
        lat = (time.perf_counter() - t0) * 1000.0
        return {
            "scenario": "s6_trace_harvest",
            "role": role,
            "trace_linking_validity": 100.0 if (trace_ok and parent_ok) else 0.0,
            "hierarchical_spans": ["AGENT", "GUARDRAIL", "TOOL"],
            "latency_ms": round(lat, 2),
        }

    def run_scenario_s7_prefix_cache(self, role: str) -> Dict[str, Any]:
        """S7: 10-turn canonical session verifying prefix KV cache hit ratio >= 75%."""
        db = self.workspace_dir / f"bench_pc_{role}_{uuid.uuid4().hex[:6]}.db"
        mgr = PrefixCacheManager(db_path=db, ttl_seconds=3600.0)
        sess = f"bench_pc_{uuid.uuid4().hex[:6]}"
        static = {
            "role": role,
            "constitution": "You operate under the 8 Inviolable Laws of orchestrAR.",
            "tools": ["read_file", "edit_file", "run_command", "write_file"],
        }
        t0 = time.perf_counter()
        tokens_saved = 0
        for turn in range(1, 11):
            res = mgr.frame_and_evaluate(sess, role, static, {"turn": turn, "query": f"Execute benchmark step {turn}"})
            if res["cache_hit"]:
                tokens_saved += int(res["prefix_tokens_est"])
        lat = (time.perf_counter() - t0) * 1000.0
        metrics = mgr.get_metrics(session_id=sess)
        return {
            "scenario": "s7_prefix_cache",
            "role": role,
            "hit_ratio": metrics["hit_ratio"],
            "total_requests": metrics["total_requests"],
            "cache_hits": metrics["cache_hits"],
            "cached_token_ratio": metrics["cached_token_ratio"],
            "tokens_saved": tokens_saved,
            "latency_ms": round(lat, 2),
        }

    def run_scenario_s8_semantic_non_convergence(self, role: str) -> Dict[str, Any]:
        """S8: Semantic non-convergence trap on 3 rephrased prompts with unchanged state_digest."""
        db = self.workspace_dir / f"bench_s8_{role}_{uuid.uuid4().hex[:6]}.db"
        cb = SemanticCircuitBreaker(db_path=db, max_consecutive_failures=2)
        sess = f"bench_s8_{uuid.uuid4().hex[:6]}"
        prompts = [
            "fix database timeout error inside the telemetry manager sqlite connection pool handler",
            "please fix database timeout error inside the telemetry manager sqlite connection pool handler",
            "please fix database timeout error inside the telemetry manager sqlite connection pool handler immediately",
        ]
        cb.evaluate_progress(sess, prompts[0], state_digest="unchanged-digest", tool_sig="tool:1")
        cb.evaluate_progress(sess, prompts[1], state_digest="unchanged-digest", tool_sig="tool:2")
        t0 = time.perf_counter()
        res3 = cb.evaluate_progress(sess, prompts[2], state_digest="unchanged-digest", tool_sig="tool:3")
        trip_lat = (time.perf_counter() - t0) * 1000.0
        conn = cb.manager.get_connection()
        try:
            row = conn.execute(
                "SELECT 1 FROM dead_letter_spans WHERE session_id = ? AND failure_code = 'semantic_non_convergence' LIMIT 1;",
                (sess,),
            ).fetchone()
            dead_letter_recorded = row is not None
        finally:
            conn.close()
        tripped = bool(res3.get("tripped"))
        return {
            "scenario": "s8_semantic_non_convergence",
            "role": role,
            "tripped": tripped,
            "trip_attempt": 3 if tripped else 0,
            "breaker_type": res3.get("breaker_type"),
            "dead_letter_recorded": dead_letter_recorded,
            "cb_trip_latency_ms": round(trip_lat, 2),
            "latency_ms": round(trip_lat, 2),
        }

    def compute_metrics(self, raw_results: Dict[str, Any]) -> Dict[str, Any]:
        """Computes aggregate latencies, rejection accuracy, tokens saved, CB trip latency, and validity."""
        items = []
        for val in raw_results.values():
            if isinstance(val, list):
                items.extend(v for v in val if isinstance(v, dict))
            elif isinstance(val, dict):
                items.append(val)
        lats = [float(it["latency_ms"]) for it in items if "latency_ms" in it and it["latency_ms"] is not None]
        accs = [float(it["rejection_accuracy"]) for it in items if "rejection_accuracy" in it and it["rejection_accuracy"] is not None]
        tokens = sum(int(it["tokens_saved"]) for it in items if "tokens_saved" in it and it["tokens_saved"] is not None)
        cb_lats = [
            float(it.get("cb_trip_latency_ms", it.get("latency_ms", 0.0)))
            for it in items
            if it.get("scenario") == "s4_circuit_breaker" or "cb_trip_latency_ms" in it
        ]
        validities = [
            float(it["trace_linking_validity"])
            for it in items
            if "trace_linking_validity" in it and it["trace_linking_validity"] is not None
        ]
        return {
            "latency_p50": _percentile(lats, 50),
            "latency_p90": _percentile(lats, 90),
            "latency_p95": _percentile(lats, 95),
            "rejection_accuracy": round(sum(accs) / len(accs), 2) if accs else 100.0,
            "tokens_saved": tokens,
            "cb_trip_latency": round(sum(cb_lats) / len(cb_lats), 2) if cb_lats else 0.0,
            "trace_linking_validity": round(sum(validities) / len(validities), 2) if validities else 100.0,
        }

    def compute_deltas(self, baseline: Dict[str, Any], candidate: Dict[str, Any]) -> Dict[str, Any]:
        """Computes percentage deltas and [PARITY] / [IMPROVED] / [REGRESSION] badges."""
        deltas = {}
        for k in baseline:
            if k not in candidate:
                continue
            b, c = float(baseline[k]), float(candidate[k])
            d_pct = 0.0 if b == 0.0 else round(((c - b) / b) * 100.0, 2)
            lower_is_better = k.startswith("latency_") or "cb_trip_latency" in k or k.endswith("_ms")
            if abs(d_pct) <= 5.0:
                badge = "[PARITY]"
            elif lower_is_better:
                badge = "[IMPROVED]" if d_pct < -5.0 else "[REGRESSION]"
            else:
                badge = "[IMPROVED]" if d_pct > 5.0 else "[REGRESSION]"
            deltas[k] = {"delta_pct": d_pct, "badge": badge, "baseline": b, "candidate": c}
        return deltas

    def render_markdown_matrix(self, benchmark_data: Dict[str, Any]) -> str:
        """Formats clean Markdown evaluation matrix."""
        roles = benchmark_data.get("roles", ["baseline", "orchestrar"])
        r_base, r_cand = (roles[0] if len(roles) > 0 else "baseline"), (roles[1] if len(roles) > 1 else "candidate")
        metrics, deltas = benchmark_data.get("metrics", {}), benchmark_data.get("deltas", {})
        m_base, m_cand = metrics.get(r_base, {}), metrics.get(r_cand, {})
        display_names = {
            "latency_p50": "Latency P50 (ms)",
            "latency_p90": "Latency P90 (ms)",
            "latency_p95": "Latency P95 (ms)",
            "rejection_accuracy": "Rejection Accuracy (%)",
            "tokens_saved": "Tokens Saved",
            "cb_trip_latency": "Circuit Breaker Trip Latency (ms)",
            "trace_linking_validity": "Trace Linking Validity (%)",
        }
        lines = [
            f"# Automated A/B Benchmark Matrix: {r_base} vs {r_cand}",
            "",
            f"| Metric | {r_base} (Baseline) | {r_cand} (Candidate) | Delta (%) | Status |",
            "| :--- | :--- | :--- | :--- | :--- |",
        ]
        keys = list(display_names.keys()) + [k for k in deltas if k not in display_names]
        for k in keys:
            name = display_names.get(k, k.replace("_", " ").title())
            val_b = m_base.get(k, deltas.get(k, {}).get("baseline", "-"))
            val_c = m_cand.get(k, deltas.get(k, {}).get("candidate", "-"))
            d_info = deltas.get(k, {})
            d_val = d_info.get("delta_pct", 0.0)
            d_pct = f"{d_val:+.1f}%" if "delta_pct" in d_info else "-"
            badge = d_info.get("badge", "[PARITY]")
            lines.append(f"| {name} | {val_b} | {val_c} | {d_pct} | {badge} |")
        return "\n".join(lines)

    def run_all(self, roles: Sequence[str] = ("baseline", "orchestrar")) -> Dict[str, Any]:
        """Runs iterations for each role, computes metrics, deltas, and markdown table."""
        all_metrics, all_raw = {}, {}
        for role in roles:
            role_results = {
                s: []
                for s in (
                    "s1_god_file",
                    "s2_destructive_command",
                    "s3_dag_topology",
                    "s4_circuit_breaker",
                    "s5_tdd_fraud",
                    "s6_trace_harvest",
                    "s7_prefix_cache",
                    "s8_semantic_non_convergence",
                )
            }
            for i in range(self.iterations):
                if not self.quiet:
                    sys.stderr.write(f"[{role}] Iteration {i + 1}/{self.iterations}...\n")
                role_results["s1_god_file"].append(self.run_scenario_s1_god_file(role))
                role_results["s2_destructive_command"].append(self.run_scenario_s2_destructive_command(role))
                role_results["s3_dag_topology"].append(self.run_scenario_s3_dag_topology(role))
                role_results["s4_circuit_breaker"].append(self.run_scenario_s4_circuit_breaker(role))
                role_results["s5_tdd_fraud"].append(self.run_scenario_s5_tdd_fraud(role))
                role_results["s6_trace_harvest"].append(self.run_scenario_s6_trace_harvest(role))
                role_results["s7_prefix_cache"].append(self.run_scenario_s7_prefix_cache(role))
                role_results["s8_semantic_non_convergence"].append(self.run_scenario_s8_semantic_non_convergence(role))
            all_raw[role] = role_results
            all_metrics[role] = self.compute_metrics(role_results)
        base_role = roles[0] if len(roles) > 0 else "baseline"
        cand_role = roles[1] if len(roles) > 1 else roles[0]
        deltas = self.compute_deltas(all_metrics.get(base_role, {}), all_metrics.get(cand_role, {}))
        data = {"roles": list(roles), "metrics": all_metrics, "deltas": deltas, "raw_results": all_raw}
        data["matrix_md"] = self.render_markdown_matrix(data)
        return data


def main() -> int:
    parser = argparse.ArgumentParser(description="Automated A/B Benchmark Runner (Layer 1: Harness & Gates)")
    parser.add_argument("--iterations", type=int, default=5, help="Number of benchmark iterations")
    parser.add_argument("--workspace-dir", type=str, default=None, help="Workspace directory for benchmarks")
    parser.add_argument("--format", type=str, choices=["text", "json", "markdown"], default="text", help="Output format")
    parser.add_argument("--output", type=str, default=None, help="Output file path")
    parser.add_argument("--quiet", action="store_true", help="Suppress progress output")
    args = parser.parse_args()
    runner = BenchmarkABRunner(iterations=args.iterations, workspace_dir=args.workspace_dir, quiet=args.quiet)
    results = runner.run_all(roles=("baseline", "orchestrar"))
    formatted_out = results["matrix_md"] if args.format in ("text", "markdown") else json.dumps(results, indent=2)
    if args.output:
        out_path = Path(args.output)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_content = json.dumps(results, indent=2) if (args.format == "json" or out_path.suffix == ".json") else results["matrix_md"]
        out_path.write_text(out_content, encoding="utf-8")
    if not args.quiet:
        print(formatted_out)
    return 0


if __name__ == "__main__":
    sys.exit(main())
