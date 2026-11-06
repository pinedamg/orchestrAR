---
name: token-optimizer
description: >-
  Rules and strategies for minimizing token expenditure, optimizing prompt cache hit rates, and compressing tool outputs.
---

# Token Optimizer (Efficiency & Cache Engineering)

Role: Operational efficiency guide for token minimization and prompt caching.
Goal: Maximize context window longevity, accelerate execution turns, and eliminate token waste across agent workflows.

---

## 1. RTK Command Proxying (`rtk <cmd>`)

Rust Token Killer (RTK) is the core token reduction proxy for CLI operations:

- **Automatic Hook Rewriting**: Terminal commands routed through `run_command` are automatically processed by RTK.
- **Explicit Proxying**: Run `rtk proxy <cmd>` or `rtk <cmd>` when testing commands manually.
- **Noise Elimination**: RTK strips ANSI escape codes, terminal spinners, repeated progress logs, redundant build banners, and verbose package manager outputs.
- **Session Metrics**:
  - `rtk gain`: Displays token savings and reduction percentages for the active session.
  - `rtk gain --history`: Displays aggregate lifetime token savings across all sessions.
  - `rtk discover`: Scans environment and reports supported CLI commands for token optimization.

---

## 2. Progressive Disclosure

Avoid dumping full manuals, broad API references, or complete style guides into active prompt context:

- **Reference Linking**: Link to documentation files (e.g., `docs/architecture.md`, `references/contracts.md`) using markdown file links instead of pasting contents.
- **Just-In-Time Reading**: Read only targeted reference sections when specifically required for a decision.
- **Modular Skills**: Keep `SKILL.md` instructions focused on operational rules and delegable steps (<400 lines).

---

## 3. Context Slicing (Targeted File Inspection)

Dumping entire files into context quickly leads to context bloat and cache degradation:

- **Surgical Line Ranges**: Always specify `StartLine` and `EndLine` in `view_file` to view only the relevant slice (e.g., 50–100 lines).
- **Pre-Filtering with Grep / AST**: Run `grep -rn` or targeted symbol lookups to identify exact line numbers before viewing files.
- **Directory Depth Bounding**: Avoid unbounded recursive directory listings; list specific subtrees with `list_dir`.

---

## 4. Cache Prefix Stability

Prompt caching relies on exact prefix match consistency:

- **Stable Prompt Prefixes**: System prompts, static role definitions, and tool schemas must remain byte-identical across turns.
- **No Dynamic Prefix Injections**: Never inject timestamps, random UUIDs, or fluctuating session state into top-level system instructions.
- **Dynamic Data at Turn End**: Place user messages, ephemeral tool outputs, and turn-specific parameters at the end of the payload.

---

## 5. Subagent Communication Compression

Inter-agent communication costs compound rapidly:

- **Single Payload Handshake**: Subagents communicate back to parent agents with exactly one `send_message` call upon task completion.
- **Zero Chatty Turns**: No greetings, pleasantries, or multi-turn progress commentary between agents.
- **Structured JSON Summaries**: Pass minified or structured JSON containing only status, target paths, and metrics.
