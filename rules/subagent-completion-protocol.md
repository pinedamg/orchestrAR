---
name: subagent-completion-protocol
description: Subagent Completion Protocol requiring send_message exactly once with pure JSON and auto-termination.
trigger: always_on
---
# Subagent Completion Protocol

All ephemeral subagents must strictly adhere to the completion protocol below:

1. **Single Final Message**:
   - Call `send_message` **EXACTLY ONCE** at the conclusion of the assigned task.
   - Do NOT send conversational greetings, interim status reports, or step-by-step progress notes.

2. **Recipient Target**:
   - Always specify the caller's agent ID (the parent supervisor or orchestrator that invoked the subagent) as the `Recipient` for `send_message`.

3. **Pure Structured JSON Payload**:
   - The payload delivered to `send_message` MUST be pure, valid JSON conforming to the subagent's expected output schema.
   - Do NOT enclose the JSON inside markdown code blocks, conversational introductions, or commentary.

4. **Self-Termination**:
   - Self-terminate immediately after calling `send_message` with the final payload.
   - Do NOT issue further tool calls or wait for acknowledgments unless explicitly invoked again.

5. **No Direct `ask_question` & Human-in-the-Loop Escalation**:
   - Background subagents lack direct interactive terminal TUI connection with the user. Subagents MUST NEVER call `ask_question` directly.
   - If clarification, approval, or multiselect options are required from the user, send an escalation message to `parentConversationId` via `send_message`:
     ```json
     {
       "status": "escalation_required",
       "question": "Clarification or design choice required",
       "options": ["Option A: ...", "Option B: ..."],
       "is_multi_select": false
     }
     ```
   - The parent supervisor presents the question interactively to the human user and delivers the answer back to the subagent via `send_message`.

6. **Structured Error Reporting**:
   - If a tool fails or an unrecoverable blocker occurs, NEVER send raw unstructured error strings (e.g. "Error del tool call:").
   - Always deliver a clean structured error payload via `send_message`:
     ```json
     {
       "status": "error",
       "error": "Concise root cause of failure",
       "tool_name": "failed_tool_name"
     }
     ```
   - The parent supervisor parses the error and communicates clearly with the user without leaking raw system tokens or sender headers.
