---
name: plan-orchestrator
description: Protocols and standards for authoring, updating, and indexing implementation plans with taskmd compliance.
---

# Plan Orchestrator

Guide and protocol for implementation plans in Antigravity ecosystem.

## 1. Single Source of Truth
- Exactly one implementation plan file per feature or architectural change.
- In repositories using `taskmd`, store plans under `docs/plans/YYYY-MM-DD-<slug>.md`.
- Frontmatter must include `id`, `title`, and `status`.

## 2. Plan Lifecycle States
- `pending`: Not yet started.
- `in-progress`: Currently under active development.
- `in-review`: Code complete, undergoing QA or code review.
- `completed`: Successfully implemented and verified.
- `blocked`: Blocked by external dependencies.
- `cancelled`: Superseded or abandoned.

## 3. Post-Implementation Archival
- Upon completion, move implemented plans to `docs/archive/` and update document index.
