# ruff: noqa: F821, F704
"""Spec-driven TDD workflow for Google Antigravity `run_workflow`.

Stages:
  1. Spec      -> Drafts Use Cases & Acceptance Criteria under spec_dir.
  2. TDD-RED   -> Writes failing tests first and runs the test suite to unlock RED.
  3. Implement -> Writes minimal modular code (<= 300 LOC/file) to reach GREEN.
  4. Verify    -> Audits tests for tautologies, missing use cases, and runs orchestrar check.
"""

task = (args.get("task") or "").strip()
if not task:
    raise ValueError("args['task'] is required")

spec_dir = (args.get("spec_dir") or "docs/specs").strip()
max_tokens = int(args.get("max_tokens") or 250_000)
max_seconds = int(args.get("max_seconds") or 600)


async def run_feature(scope):
    phase("Spec")
    spec = await agent(
        prompt=(
            f"Draft a concise Markdown specification under `{spec_dir}/` for:\n{task}\n\n"
            "Requirements:\n"
            "- Include `## Use Cases` and `## Acceptance Criteria` headings.\n"
            "- Do NOT write or modify production code in this phase.\n"
            "- Call `finish` with spec_path and enumerated use_cases."
        ),
        schema={
            "type": "object",
            "required": ["spec_path", "use_cases"],
            "properties": {
                "spec_path": {"type": "string"},
                "use_cases": {"type": "array", "items": {"type": "string"}},
            },
        },
        role="Spec Author",
    )

    phase("TDD-RED")
    red = await agent(
        prompt=(
            f"Read `{spec['spec_path']}` and write failing unit/integration tests covering every use case:\n"
            f"{spec['use_cases']}\n\n"
            "Requirements:\n"
            "- Do NOT modify production code yet (tdd_red_lock is active).\n"
            "- Run the project's test command and confirm tests genuinely fail (RED).\n"
            "- Call `finish` with test_files, test_cmd, and red_verified."
        ),
        schema={
            "type": "object",
            "required": ["test_files", "test_cmd", "red_verified"],
            "properties": {
                "test_files": {"type": "array", "items": {"type": "string"}},
                "test_cmd": {"type": "string"},
                "red_verified": {"type": "boolean"},
            },
        },
        role="Test Author",
    )
    if not red.get("red_verified"):
        raise RuntimeError(f"TDD-RED did not observe a failing test run for {red.get('test_files')}")

    phase("Implement")
    impl = await agent(
        prompt=(
            f"Implement the minimal production changes needed so `{red['test_cmd']}` passes (GREEN).\n"
            f"Follow `{spec['spec_path']}` and respect file limits (<= 300 LOC/file), SOLID, DRY, KISS, and Code as Recipe.\n"
            "Call `finish` with changed_files and green_verified."
        ),
        schema={
            "type": "object",
            "required": ["changed_files", "green_verified"],
            "properties": {
                "changed_files": {"type": "array", "items": {"type": "string"}},
                "green_verified": {"type": "boolean"},
            },
        },
        role="Implementer",
    )

    phase("Verify")
    review = await agent(
        prompt=(
            f"Audit changed files {impl['changed_files']} and tests {red['test_files']} against {spec['use_cases']}.\n"
            "- Flag any tautological tests or trivial assertions.\n"
            "- Run `orchestrar check` if installed (or `bin/orchestrar check`) plus the test suite.\n"
            "- Call `finish` with approved, tautological_tests, missing_use_cases, and notes."
        ),
        schema={
            "type": "object",
            "required": ["approved", "tautological_tests", "missing_use_cases", "notes"],
            "properties": {
                "approved": {"type": "boolean"},
                "tautological_tests": {"type": "boolean"},
                "missing_use_cases": {"type": "array", "items": {"type": "string"}},
                "notes": {"type": "string"},
            },
        },
        role="Quality Reviewer",
    )

    usage = tokens_used(scope)
    log(
        f"spec_tdd_loop finished: approved={review['approved']} "
        f"tokens_total={usage['total_tokens']} cache_read={usage['cache_read_tokens']}"
    )
    return {"spec": spec, "red": red, "implement": impl, "verify": review, "tokens": usage}


try:
    result = await with_budget(
        run_feature,
        max_tokens=max_tokens,
        max_agents=4,
        max_seconds=max_seconds,
    )
except BudgetExceeded as exc:
    log(f"spec_tdd_loop aborted by budget: {exc}")
    raise
result
