# RFC 2026-11-06: Pluggable Governance Architecture and Community Shims

- **Status**: Proposed
- **Author**: orchestrAR Engineering Lead
- **Date**: 2026-11-06
- **Target Release**: orchestrAR v0.3.0
- **Scope**: Extensible runtime guardrails, POSIX shim protocols, and declarative architectural rule packs.

---

## 1. Executive Summary

orchestrAR enforces deterministic runtime invariants (<15ms, $0 token cost) across multi-agent tool execution via local Python hooks. As engineering organizations adopt orchestrAR across diverse technology stacks and architectures, hardcoding governance rules into monolithic Python scripts restricts extensibility.

This RFC defines the roadmap for a **Pluggable Governance Architecture**:
1. High-throughput POSIX executable shims (Rust/Go binaries, ast-grep rules, Python scripts).
2. Atomic Pre/PostToolUse interceptor gates alongside composite skill/subagent bundles.
3. Declarative project manifests (`orchestrar.yaml`) specifying domain guardrails (Hexagonal Architecture, Domain-Driven Design, Clean Architecture, and SRE/Infra packs).

---

## 2. Architectural Dimensions & Trade-Offs

### 2.1 POSIX Executable Shims vs Pure Python Hooks

To support cross-language ecosystems and sub-millisecond execution budgets, orchestrAR introduces a uniform POSIX Process Protocol:

| Dimension | Native Python (`scripts/*.py`) | Compiled Rust/Go Shims | Structural AST (`ast-grep` / `tree-sitter`) |
| :--- | :--- | :--- | :--- |
| **Cold Start Latency** | 25ms - 45ms (CPython startup) | **<2ms** (zero runtime overhead) | 5ms - 10ms (native C bindings) |
| **Ecosystem Reach** | Universal scripting; zero compile step | Standalone static binaries | Language-agnostic pattern matching |
| **Target Use Cases** | Dynamic state management (`harness.db`) | High-frequency AST / line counting | Syntactic boundary & anti-pattern gates |
| **Packaging** | Source scripts & pip wheels | Prebuilt platform binaries via GitHub | YAML/JSON declarative rule packs |

**Roadmap Direction**: The core kernel remains zero-dependency Python 3 standard library, while the interceptor dispatcher allows delegating specific gate checks to compiled binaries or `ast-grep` binaries discovered on `PATH`.

---

### 2.2 Atomic Interceptor Gates vs Composite Subagent Bundles

Extensions will be packaged in two distinct modular tiers:

1. **Atomic Interceptors (Micro-Gates)**:
   - Target single tool invocations (`PreToolUse` / `PostToolUse`).
   - Run synchronously with standard stdin/stdout JSON contract:
     `{"tool_call": { ... }, "context": { ... }} -> {"decision": "allow"|"deny", "reason": "..."}`.
   - Examples: `god-file-gate` (<400 lines), `command-sandbox-gate`, `forbidden-import-gate`.

2. **Domain Packs & Skill Bundles**:
   - Composite extensions combining declarative schemas, domain subagent definitions, and dedicated prompt directives.
   - Examples: `hexagonal-architecture-pack`, `terraform-safety-pack`, `gdpr-data-sanitizer`.

---

### 2.3 Declarative Project Manifest: `orchestrar.yaml`

Projects declare architectural invariants and enabled plugin shims via a root `orchestrar.yaml`:

```yaml
version: 1
governance:
  max_file_lines: 400
  max_tsx_lines: 450
  circuit_breaker:
    max_identical_errors: 3
    window_seconds: 60

architecture:
  pattern: hexagonal
  boundaries:
    - layer: domain
      forbidden_dependencies: [infrastructure, application, ui]
    - layer: application
      forbidden_dependencies: [infrastructure, ui]
    - layer: infrastructure
      allowed_dependencies: [domain, application]

shims:
  pre_tool_use:
    - name: ast-boundary-guard
      command: ast-grep run --config .orchestrar/rules/hexagonal.yml
      on_failure: deny
    - name: fast-line-counter
      command: orchestrar-shim-linecount --max 400
      fallback: python3 scripts/check_god_files.py

plugins:
  - name: terraform-infra-pack
    source: github.com/orchestrar/plugin-terraform@v1.0.0
```

---

## 3. Implementation Plan & Milestones

1. **Phase 1: Process Dispatch Protocol (v0.2.1)**:
   - Introduce `scripts/shim_dispatcher.py` to route gate evaluations to external executables.
   - Enforce POSIX JSON envelope compatibility across all existing gates.

2. **Phase 2: Declarative Manifest Parser (v0.2.5)**:
   - Add zero-dependency YAML/JSON config reader for `orchestrar.yaml`.
   - Support project-level overrides for line budgets and architecture layers.

3. **Phase 3: Community Plugin Ecosystem (v0.3.0)**:
   - Launch official plugin repository `orchestrar/plugins`.
   - Distribute compiled shims for Linux and macOS.\n