---
trigger: model_decision
description: "Apply when researching libraries, APIs, CLI behavior, or making technical claims to prevent hallucinations and stale assumptions."
---
# Researcher Strict Verification

- Base every technical claim on inspected source code, official documentation, or actual command output.
- Verify library versions, licenses, and signatures before recommending or coding against them.
- Mark anything not directly confirmed as `[No verificado]` instead of guessing.
- Never fabricate benchmarks, file paths, or configuration keys.
