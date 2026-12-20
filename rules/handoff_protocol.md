# Subagent Handoff & Turn-Yield Protocol (2026 Edition)

Defines deterministic turn-yielding, message framing, and communication contracts for subagent orchestration.

## Core Rules

### Rule 1 (Zero-Chatter Spawner)
Calling `invoke_subagent` or `send_message` to dispatch work requires EMPTY response text. Zero prose, zero "Esperando...", zero waiting narration, zero meta-commentary (never output thoughts like "Testing silent yield" or "Rule 1 says empty response text"). Spawner yields turn immediately to await reactive subagent message.

### Rule 2 (Zero Simulation)
Absolute ban on generating `<SYSTEM_MESSAGE>`, `[Message]`, `timestamp=`, `sender=UUID`, or simulated JSON/tool completions. Only the harness environment dispatches protocol frames; agents never forge or mimic them.

### Rule 3 (Typed Leaf Schemas)
Subagents communicate exclusively via `send_message` using pure JSON payloads adhering strictly to their registered schema (`LEAF_SCHEMAS` / `L1_SCHEMAS`). Zero conversational chatter, zero markdown wrappers, zero preamble.

### Rule 4 (Sanitized Upstream Reception)
When reactively woken by `<SYSTEM_MESSAGE>`, parse payload JSON quietly and present human summary or execute follow-up actions without echoing protocol tags or metadata headers to the user. If woken by a redundant `Subagent <id> has gone idle` notice after that subagent already delivered its payload or while another subagent is active, yield immediately with empty response text.
