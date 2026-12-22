---
name: spec-tdd-workflow
description: >-
  Run orchestrAR v2's staged Spec -> TDD-RED -> Implement -> Verify loop using
  Antigravity's native `run_workflow` tool with `bdd_spec_gate` and `tdd_red_lock`.
---

# Spec-Driven TDD Workflow (`spec_tdd_loop.py`)

Use this skill when implementing a non-trivial feature where you want Antigravity
to enforce Use Cases, verified failing tests (RED), minimal implementation, and
anti-tautology review inside a bounded token budget.

## Invocation

Pass the path to `workflows/spec_tdd_loop.py` (from the plugin root or repo
root) to `run_workflow`:

```python
run_workflow(
    ScriptPath="workflows/spec_tdd_loop.py",
    Description="Spec -> TDD-RED -> Implement -> Verify",
    Args={
        "task": "Describe the feature and acceptance boundaries cleanly",
        "spec_dir": "docs/specs",   # optional (default: docs/specs)
        "max_tokens": 250000,       # optional (includes cache_read_tokens)
        "max_seconds": 600,         # optional wall-clock cap
    },
)
```

## How It Pairs With `orchestrAR` Hooks

1. **Spec (`Phase 1`):** Author drafts `## Use Cases` and `## Acceptance Criteria`,
   satisfying `bdd_spec_gate` before new production files are created.
2. **TDD-RED (`Phase 2`):** Test Author writes tests first and runs the test
   runner; `PostToolUse` records the failing exit code in `$PLUGIN_DATA/state/`
   to unlock `tdd_red_lock`.
3. **Implement (`Phase 3`):** Implementer writes cohesive modules under `line_budget`
   and `[architecture]` layer boundaries until tests pass (GREEN).
4. **Verify (`Phase 4`):** Quality Reviewer checks for tautological tests, missing
   use cases, and runs `./bin/orchestrar check`.

After the workflow completes, inspect exact native token spend and hook gates
via `./bin/orchestrar report` (or `task report`).
