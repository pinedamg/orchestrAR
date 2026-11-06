---
trigger: always_on
---

# Anti-God-Files & Modular Architecture Rule (2026)

1. **Max File Size Constraints**:
   - New code files MUST NOT exceed 400 lines (soft limit: 250 lines).
   - Frontend TSX files: maximum 450 lines.
   - If a new feature or method pushes a file over 250 lines, extract a dedicated service object, hook, or subcomponent.

2. **Single Responsibility (SRP)**:
   - One primary class or component per file.
   - Do not bundle helper classes or multi-purpose utilities into core domain files.

3. **PreToolUse Hook Enforcement**:
   - Automated hook `anti-god-file-gate` will block any `write_to_file` or `replace_file_content` that breaches these limits.
   - When blocked, do NOT force or bypass: decompose the logic into modular files.
