# Deep Research & Knowledge Extraction Guidelines (2026)

## 1. Documentation Scraping via `.md`
- Many modern tech sites (GitHub, Cloudflare, popular frameworks, Stripe, Deno, Supabase) serve LLM-optimized raw markdown when `.md` is appended to the doc URL.
- Example:
  - Web: `https://docs.anthropic.com/en/docs/build-with-claude/tool-use`
  - Raw: `https://docs.anthropic.com/en/docs/build-with-claude/tool-use.md`
- Always try `.md` first via `read_url_content` or `curl`. If 404, fall back to HTML parser.

## 2. Temporal Grounding & Version Precision
- Check package version before recommending code (e.g. major version architectural shifts in popular frameworks, Python 3.11+ type unions).
- Reject deprecated methods (e.g., legacy APIs in modern framework versions, old SDK signatures).
- Extract exact, verbatim type signatures. Never synthesize or imagine options.
