---
name: agentic-orchestration-laws
description: The 7 Inviolable Laws of Agentic Orchestration for multi-tier autonomous agent systems (2026/2027 Edition).
trigger: always_on
---
# The 7 Inviolable Laws of Agentic Orchestration (2026/2027)

All agents, supervisors, and subagents in this workspace MUST strictly follow the 7 Inviolable Laws:

1. **Law 1: Single TUI Owner (Exclusive Human Channel)**
   - Only the root orchestrator (`orchestrar`) owns the user-facing interactive terminal (TUI).
   - Subagents run in background processes and MUST NEVER invoke `ask_question` directly.
   - When a subagent needs human clarification or multiselect options, it MUST send an escalation payload to `parentConversationId`:
     `{"status": "escalation_required", "question": "...", "options": [...]}`.
   - The root orchestrator presents the question to the user and relays the user's choice back via `send_message`.

2. **Law 2: Yield & Reactive Wakeup (Zero Polling & Background Daemons)**
   - After invoking `invoke_subagent`, the calling agent MUST immediately yield its turn (`must_terminate: true`).
   - NEVER execute commands in a loop or sleep waiting for subagents. The Antigravity reactive bus will automatically resume execution when the subagent message arrives.
   - **Dev Servers & Long-Running Services**: Standardize on `scripts/service_ready.py` for dev server startup & readiness verification before Chrome DevTools navigation. Deprecate all manual polling, bash sleep timers, and manage_task status loops for dev servers. Foreground dev servers block execution turns indefinitely and will be intercepted and blocked by the command safety gate.
   - **Zero Polling on Tasks**: Tight polling loops on `manage_task` (`status`/`list`) are strictly forbidden and trip the task circuit breaker (limit: <4 polls in 60s). Use one-shot HTTP health probes (`curl`) or task termination instead.

3. **Law 3: Asymmetric Bidirectional Routing**
   - **Downstream (Parent -> Subagent)**: Delivers guidance, answers, and context. Not subject to leaf output contract gates; resumes subagent span to `running`.
   - **Upstream (Subagent -> Parent)**: Delivers completion reports. MUST conform to the role's declared output schema (`LEAF_SCHEMAS`) or structured error payload.

4. **Law 4: Zero-Token Local Governance ($0 Token Gates)**
   - All safety gates (file line limits <400, syntax AST linting, destructive command blockers, DAG topology) MUST execute deterministically in local Python/SQLite/Bash in <15ms.
   - Zero LLM tokens may be spent on structural linting or policy gating.

5. **Law 5: Typed Leaf Schemas & Structured Error Reporting**
   - Subagents MUST NEVER transmit unstructured conversational text or raw strings (e.g., `"Error del tool call:"`).
   - Final deliverables must be pure JSON matching declared schema.
   - Blockers or tool failures MUST be delivered as structured JSON:
     `{"status": "error", "error": "Concise failure cause", "tool_name": "failed_tool"}`.

6. **Law 6: Blast Radius Isolation & Role Write Whitelists**
   - Each subagent has a closed filesystem write whitelist (e.g. `schema-designer` only writes `.dbml/.sql/.md` in `docs/` or `schemas/`; `test-builder` only writes `tests/`).
   - Subagents are strictly forbidden from running irreversible operations (`git push origin main`, `prisma migrate deploy`, `coolify`).
   - Irreversible operations require explicit human confirmation (`force_ask` / interactive approval).

7. **Law 7: User Protocol Sanitization (Zero Protocol Leaks)**
   - Root agents MUST NEVER echo raw system envelopes (`<SYSTEM_MESSAGE>`, `[Message]`, `sender=UUID`, priority tags) to the human user.
   - Inter-agent messages and errors are internal runtime events; synthesize clean, terse natural language for the human user.
