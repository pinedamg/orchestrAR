# External Harness Protocol v1

`orchestrAR` invokes user-configured external harnesses declared under `[[harnesses.external]]` in `orchestrar.toml`. Each harness is an isolated executable communicating strictly over `stdin` and `stdout` JSON.

## Configuration

```toml
[[harnesses.external]]
name = "no-todo-in-prod"
enabled = true
events = ["pre_write", "check"]   # pre_write | pre_command | check
command = "./scripts/no-todo.sh"
timeout_ms = 2000
```

## Input (`stdin`) — `Event`

```json
{
  "protocol_version": 1,
  "kind": "pre_write",
  "mode": "hook",
  "cwd": "/abs/path/to/repo",
  "conversation_id": "conv-123",
  "transcript_path": "/abs/path/to/transcript.jsonl",
  "step_idx": 7,
  "tool_name": "edit_file",
  "command": "",
  "is_daemon": false,
  "virtual_file": {
    "path": "internal/core/app/dispatcher.go",
    "exists": true,
    "existing_lines": 58,
    "prospective_lines": 62,
    "content": "package app\n..."
  }
}
```

## Output (`stdout`) — `Decision`

```json
{
  "decision": "allow",
  "rule": "no-todo-in-prod",
  "reason": ""
}
```

Valid `decision` values: `allow`, `warn`, `force_ask`, `deny`.
Precedence when multiple harnesses run: `deny > force_ask > warn > allow`.

In Antigravity `hook --pre` mode, `warn` maps to `{"decision":"allow"}` on `stdout` and prints the warning to `stderr` to comply with Antigravity's strict protojson contract.

## Errors & Timeouts

- Default timeout is `2000ms` (`timeout_ms`).
- In `hook` mode (`PreToolUse`): non-zero exit, timeout, or invalid JSON degrades to `warn` and is recorded in `$PLUGIN_DATA/events.jsonl`.
- In `check` mode (`lefthook` / CI): non-zero exit, timeout, or invalid JSON returns `deny` (*fail-closed*).

## Minimal Examples

### Python
```python
#!/usr/bin/env python3
import json, sys

ev = json.load(sys.stdin)
vf = ev.get("virtual_file") or {}
if "TODO_BLOCK" in (vf.get("content") or ""):
    print(json.dumps({"decision": "deny", "rule": "no-todo", "reason": "TODO_BLOCK found"}))
else:
    print(json.dumps({"decision": "allow", "rule": "no-todo"}))
```

### Bash (`jq`)
```bash
#!/usr/bin/env bash
content="$(jq -r '.virtual_file.content // ""')"
if grep -q 'TODO_BLOCK' <<< "$content"; then
  echo '{"decision":"deny","rule":"no-todo","reason":"TODO_BLOCK found"}'
else
  echo '{"decision":"allow","rule":"no-todo"}'
fi
```
