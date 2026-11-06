---
name: engram-memory
description: >-
  Hygiene protocol for Engram vector memory. Defines what gets stored,
  how stale facts are invalidated, and how accumulation poisoning is prevented.
  Use whenever an agent persists knowledge across sessions.
---

# Engram Memory Hygiene (Anti-Poisoning Protocol)

## 1. Ingress Filter: What IS Stored

Only use `mem_save` for:

1. **Architecture Decision Records (ADRs)**: Technical choices agreed upon with the user that must persist across sessions.
   - Example: "Use PostgreSQL instead of MySQL for JSONB indexing support."
2. **Verified Error Patterns**: Resolved bugs with their specific fix, validated in production or deterministic tests.
   - Example: "Error X is resolved by Y (verified in commit abc123)."
3. **User Preferences**: Explicit user rules regarding workflow and tooling.
   - Example: "User prefers minitest over rspec."

## 2. Ingress Filter: What Is NOT Stored

**PROHIBITED** to use `mem_save` for:
- Ephemeral implementation plans (these belong in `docs/plans/`).
- Session or conversation summaries.
- Raw source code or long snippets.
- Provisional decisions not yet validated by the user.
- Frequently changing data (package versions, temporary URLs).

## 3. Invalidation Protocol (mem_judge)

**STRICT RULE**: Before saving a new fact that contradicts or supersedes a previous one, the agent MUST:

1. Execute `mem_search` on the topic of the new fact.
2. If a contradictory prior observation is found, execute `mem_judge` to mark it as refuted.
3. Only after invalidating the stale entry, store the new fact via `mem_save`.

This prevents the agent from retrieving two contradictory versions of the same fact and hallucinating.

## 4. Context Queries

- At the start of Gate 2 (Architecture Alignment), the orchestrator must execute `mem_context` or `mem_search` to retrieve ADRs relevant to the current feature.
- Limit queries to at most 5 results to avoid context bloat.

## 5. Periodic Auditing

- Execute `mem_review` at least once a month to inspect memory health.
- Purge observations with zero hits over the last 30 days using `mem_judge`.
- Keep the knowledge base lean and high-signal.
