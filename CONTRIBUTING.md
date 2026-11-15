# Contributing to orchestrAR

Thank you for contributing to **orchestrAR** — the deterministic runtime governance and observability kernel for multi-agent CLI systems.

To keep the kernel fast (`<15ms` gate execution), zero-dependency at runtime, and 100% deterministic, all contributions must adhere to the following engineering invariants.

---

## 1. Zero-Token Deterministic Test Suite

Every safety gate, lifecycle transition, and telemetry sink is verified offline using Python's standard `unittest` runner with zero LLM token consumption and zero external network calls.

Before submitting a Pull Request, run the verification suite from the repository root:

```bash
# Run the core deterministic unit & contract test suite (<1s, $0 token cost)
make test

# Run full suite including script-level regression tests
make test-full

# Run AST syntax validation across all scripts, skills, and tests
make lint
```

All tests must use isolated temporary SQLite databases (`tempfile.TemporaryDirectory()` and `HARNESS_STATE_DB` / `HARNESS_TELEMETRY_DB` overrides) rather than mutating global user state.

---

## 2. Strict Red-Green-Refactor TDD Protocol

Every bugfix, safety gate rule, or feature must follow strict Test-Driven Development:

1. **RED**: Write a deterministic unit test in `tests/` that reproduces the issue or specifies the new contract, and verify that it fails cleanly.
2. **GREEN**: Implement the minimal cohesive code in `scripts/` to make the failing test pass without breaking existing suites.
3. **REFACTOR**: Clean up duplication, verify AST syntax (`make lint`), and ensure strict compliance with line budgets.

---

## 3. Anti-God-Files Hard Limit (<400 Lines)

`orchestrAR` enforces its own architectural boundaries via `scripts/check_god_files.py`:

- **Hard Limit**: No Python script, test module, markdown document, or configuration file may exceed **400 lines** (450 lines for TSX/UI templates).
- **Single Responsibility**: If a module approaches 350 lines, extract cohesive helper functions or state objects into a dedicated module rather than compressing formatting or stripping docstrings.
- **No Bypass**: Never disable or bypass the Anti-God-File gate.

---

## 4. 1-Click Local Telemetry Demo (`make demo`)

When modifying `scripts/telemetry_server.py`, `scripts/telemetry_manager.py`, `scripts/telemetry_demo_seed.py`, or `ui/index.html`, verify your changes visually using the zero-dependency live control panel:

```bash
# Launch the live SSE dashboard with pre-seeded multi-tier L0->L1->L2 spans
make demo
```

Then open `http://127.0.0.1:8765` in your browser to inspect:
- Real-time hierarchical agent spans (`orchestrar` -> `tech-architect` / `code-engineer` -> leaf workers)
- Denied destructive command traces and token savings metrics
- Semantic circuit-breaker events and HITL single-use approval state

---

## 5. Clean Repository Boundaries & Git Safeguards

orchestrAR strictly prohibits committing internal planning documents, private developer logs, or scratchpads:

- **Forbidden Paths**: Never commit files matching `docs/internal/`, `docs/private/`, `*.plan.md`, `*scratch*`, `memory/backups/`, or `run/`.
- **Public Documentation**: Place public implementation plans in `docs/plans/`, public architectural designs in `docs/rfcs/`, API/schema contracts in `docs/contracts/` and `docs/schemas/`, and public assets in `docs/assets/`.
- **Gitignore Enforcement**: All ephemeral agent planning artifacts must remain local and ignored by `.gitignore`.

---

## 6. Pull Request Checklist

- [ ] `make lint` passes with zero AST warnings.
- [ ] `make test` and `make test-full` pass 100% offline.
- [ ] All modified and created files are strictly under **400 lines**.
- [ ] No workstation-specific paths, secrets, or external network dependencies are introduced.
- [ ] No internal planning documents, private scratchpads, or runtime logs are committed.
