---
name: mutation-test
description: >-
  On-demand skill to audit unit test effectiveness via controlled code sabotage
  (mutation testing). 100% deterministic, 0 LLM tokens.
  Invoke explicitly on critical modules (payments, auth, transactional logic).
---

# Mutation Testing Skill (Stack-Agnostic)

## 1. What Is Mutation Testing?

An external tool (non-AI) automatically mutates your code: swaps `>` with `<`, removes `return` statements, or inverts boolean conditions, then runs your test suite. If tests still pass after sabotage, your tests are blind to that change and fail to protect that logic.

**Key Metric**: Mutation Score = Killed Mutants / Total Mutants. Target: >= 70% in critical modules.

## 2. Mutator Detection by Stack

The agent must detect the project ecosystem and invoke the native tool:

| Config File | Stack | Mutator | Command |
|-------------|-------|---------|---------|
| `package.json` | JS/TS | Stryker | `npx stryker run` |
| `Gemfile` | Ruby | Mutant | `bundle exec mutant run --use rspec "ModuleName"` |
| `pyproject.toml` | Python | mutmut | `mutmut run --paths-to-mutate=<file>` |
| `go.mod` | Go | go-mutesting | `go-mutesting ./...` |
| `Cargo.toml` | Rust | cargo-mutants | `cargo mutants --file <file>` |
| `pubspec.yaml` | Dart | - | No mature mutator; use line/branch coverage as proxy |

## 3. Surgical Execution (Diff-Only)

To avoid 20–40 minute full-suite runs:

1. Identify modified files: `git diff --name-only HEAD`
2. Filter business logic files only (exclude tests, configs, migrations).
3. Pass only those target files to the mutator.
4. Stryker example: `npx stryker run --mutate "src/payments/**/*.ts"`
5. Mutant example: `bundle exec mutant run --use minitest "Checkout"`

## 4. When to Invoke This Skill

- After writing tests for financial logic, authentication, or authorization rules.
- When the user explicitly requests: "verify that the tests actually catch regressions".
- During periodic test quality audits.

## 5. When NOT to Invoke

- On every commit (too slow).
- On configuration files, CSS, or pure layout components.
- If the project does not have the mutation tool installed (inform the user; do not force installation).

## 6. Interpreting Results

- **Score >= 70%**: Robust test suite. Approve.
- **Score 50–70%**: Weak coverage. Suggest targeted assertions for surviving mutants.
- **Score < 50%**: Blind test suite. Block task completion and report surviving mutants to the user.
