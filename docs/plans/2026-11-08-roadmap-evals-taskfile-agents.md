# Taskmd: Roadmap Evals, Taskfile & Multi-Agent Standard

```yaml
id: 2026-11-08-roadmap-evals-taskfile-agents
title: Roadmap Evals (Promptfoo), Taskfile and Multi-Agent Standardization
status: pending
created: 2026-11-08
owner: product-lead
tags:
  - roadmap
  - devx
  - evals
  - taskfile
  - promptfoo
  - agents
  - observability
```

## Context & Objectives
Consolidate orchestrAR developer experience, deterministic evaluation pipelines, agent communication contracts, and telemetry. This roadmap unifies test execution, prompt validation, subagent schema typing, and OpenTelemetry integration.

---

## Non-Goals (Out of Scope)
- No custom LLM gateway or model training infrastructure.
- No UI/dashboard development for evaluation results (use Promptfoo CLI / static viewer or Langfuse cloud/self-hosted).
- No production deployment orchestration or Kubernetes Helm charts.

---

## Phase 1: Taskfile.yml Runner Migration & Standardization
Target: Unify local and CI execution under `Taskfile.yml` replacing ad-hoc scripts.

- [ ] Define root `Taskfile.yml` schema and environment profiles (`dev`, `ci`, `test`).
- [ ] Task `test`: Run unit, integration, and property-based test suites with coverage thresholds.
- [ ] Task `lint`: Static analysis, formatting check, and pre-commit checks.
- [ ] Task `ast-gates`: Enforce code architecture boundaries and modular line count constraints.
- [ ] Task `bench`: Execute performance benchmarks (RTK gain, throughput, latency).
- [ ] Update documentation and CI GitHub Actions to run tasks via `task <name>`.

---

## Phase 2: Promptfoo Setup & Deterministic Prompt Evals
Target: Deterministic CI assertions for prompts, avoiding LLM-as-a-judge token drain when possible.

- [ ] Create `promptfoo.yaml` configuration with orchestrAR prompt test suites.
- [ ] Define zero-token cost deterministic assertions (regex, JSON schema validation, substring matching, exit codes).
- [ ] Define graded evaluations for reasoning/planning outputs with local or cached models.
- [ ] Add `task eval` to `Taskfile.yml` for automated prompt validation.
- [ ] Set up CI step in GitHub Actions for automated prompt regression detection.

---

## Phase 3: AGENTS.md Standardization & Typed Leaf Schemas
Target: Formalize multi-agent communication contracts and dispatch workflows.

- [ ] Audit and normalize `AGENTS.md` specifying agent roles, responsibilities, and access boundaries.
- [ ] Define formal JSON Schemas for subagent `send_message` leaf communications:
  - `requirements-analyst`: Intake schema, grilled questions, user confirmation format.
  - `tech-researcher`: Research query, findings, benchmark payload.
  - `schema-designer`: DBML/DDL contract format.
  - `test-builder`: Failing test inventory and execution status.
  - `modular-coder`: Patch summary, files touched, test verification status.
- [ ] Enforce typed payload validation at turn-yield and upstream reception.
- [ ] Document handoff and turn-yield protocols directly referenced by agents.

---

## Phase 4: Observability (OpenInference / Langfuse) & Extensible Benchmarks
Target: Trace spans, tokens, and latency across agent workflows and external calls.

- [ ] Integrate OpenTelemetry / OpenInference instrumentation hooks for subagent dispatches and MCP tool calls.
- [ ] Configure optional Langfuse exporter via environment variables (`LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY`, `LANGFUSE_HOST`).
- [ ] Build extensible synthetic benchmark suite testing end-to-end multi-agent handoffs under varying loads.
- [ ] Task `bench:otel`: Benchmark overhead metric collection with zero runtime degradation.

---

## Milestones & Review Gates
- **Gate 1 (Taskfile + Promptfoo)**: Local execution deterministic; `task test` and `task eval` pass in CI.
- **Gate 2 (Typed Agents)**: All subagent messages validate against schemas; zero parsing errors in multi-turn traces.
- **Gate 3 (Telemetry)**: Traces available in Langfuse/OTel collector with prompt cost and latency tracking.
