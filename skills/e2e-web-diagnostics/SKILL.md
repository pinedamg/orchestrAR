---
name: e2e-web-diagnostics
description: Standardized multi-layer E2E web diagnostic audit covering preflight, visual screenshots, network/CORS, console errors, and storage state.
---

# E2E Web Diagnostics Skill

Standardized runbook for autonomous multi-layer health inspection and diagnostics of web endpoints, applications, and headless browser sessions.

## Multi-Layer Diagnostic Audit Pipeline

When auditing an endpoint (e.g. `target_url`), execute the following audit phases systematically:

### 1. Preflight CLI Check
- Verify target reachability, HTTP status code, DNS resolution latency, and SSL certificate validity using `curl` or port checks:
  ```bash
  curl -I --connect-timeout 5 --max-time 10 -s -o /dev/null -w "%{http_code} %{time_namelookup} %{ssl_verify_result}" <target_url>
  ```
- Inspect essential security headers:
  - `Content-Security-Policy` (CSP)
  - `Access-Control-Allow-Origin` (CORS)
  - `Strict-Transport-Security` (HSTS)
- If target is unreachable (`status_code == 0` or connection refused), mark verdict as `BLOCKED` with root cause `INFRA_TIMEOUT` or `NETWORK`.

### 2. Visual Viewport Capture
- Connect to page using `chrome-devtools` MCP:
  - `navigate_page` to `target_url`.
  - Validate default or target viewport dimensions (e.g. 1280x720).
  - Capture deterministic full-page or viewport screenshot via `take_screenshot` specifying explicit `filePath`:
    ```json
    { "filePath": "/tmp/diagnostics-screenshot-<timestamp>.png" }
    ```
- Detect visual layout shifts and critical a11y violations (missing labels, broken contrast, unhandled modal overlays).

### 3. Network & CORS Audit
- Retrieve telemetry via `list_network_requests`:
  - Enumerate all requests, total count, and total load duration (`duration_ms`).
  - Isolate failed requests (HTTP status >= 400, net::ERR_*, stalled).
  - Detect CORS policy violations (missing CORS headers, preflight OPTIONS rejection).

### 4. Console & Runtime Exception Audit
- Fetch logs via `list_console_messages`:
  - Identify uncaught exceptions, unhandled Promise rejections, and console errors (`level: "error"`).
  - Extract stack traces, source file paths, and line numbers.
  - Sanitize raw exception strings before final reporting.

### 5. Storage & Client State Evaluation
- Execute script evaluations (`evaluate_script`) to inspect:
  - `localStorage` key names.
  - `sessionStorage` key names.
  - Cookies (domain, secure, httpOnly, sameSite attributes).
  - Detect missing authentication tokens or corrupted state.

---

## Output Contract Compliance

All diagnostic executions must produce output strictly adhering to `docs/contracts/e2e-web-diagnostics-report.schema.json`:

```json
{
  "run_id": "uuid-v4",
  "session_id": "session-identifier",
  "timestamp": "2026-10-30T15:00:00Z",
  "target_url": "http://localhost:3000/dashboard",
  "verdict": {
    "status": "PASS | WARN | FAIL | BLOCKED",
    "severity": "NONE | LOW | MEDIUM | HIGH | CRITICAL",
    "summary": "Brief explanation of audit findings",
    "primary_root_cause": "NETWORK | CORS | AUTH | DOM_MUTATION | RACE_CONDITION | LOGIC_ERROR | INFRA_TIMEOUT | null",
    "recommended_action": "Targeted patch or configuration update"
  },
  "preflight": {
    "status_code": 200,
    "reachable": true,
    "dns_lookup_ms": 1.2,
    "ssl_valid": true,
    "security_headers": {
      "csp": null,
      "cors_allow_origin": "*",
      "hsts": null
    }
  },
  "visual": {
    "screenshot_path": "/tmp/diagnostics-screenshot-1730300400.png",
    "viewport": { "width": 1280, "height": 720 },
    "layout_shift_detected": false,
    "a11y_violations": []
  },
  "network": {
    "total_requests": 14,
    "duration_ms": 230,
    "cors_errors": [],
    "failed_requests": []
  },
  "console_errors": [],
  "storage": {
    "cookies_count": 0,
    "cookies": [],
    "local_storage_keys": [],
    "session_storage_keys": []
  }
}
```

## Watchdog & Process Safety
- Enforce strict 10s per-tool execution watchdog.
- Close orphan DevTools pages and context deterministically on exit.
