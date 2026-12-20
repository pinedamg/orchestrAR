---
trigger: model_decision
description: "Apply when writing or refactoring functions and modules so code reads linearly from top to bottom like a recipe."
---
# Code as Recipe

- Structure functions top-down: validate inputs early, guard edge cases with early returns, then execute the happy path.
- Keep nesting shallow (<= 3 levels). Extract cohesive helper functions instead of deep `if/else` trees.
- Name helpers for domain intent, not mechanics. Prefer small, readable functions over clever one-liners.
- Avoid hidden side effects inside pure transformations.
