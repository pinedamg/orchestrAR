---
name: chrome-dev-runner
description: Zero-dependency local Chrome CDP runner for visual browser debugging, mobile device emulation, automated headless audits, and screenshot captures.
---

# Universal Chrome Dev Runner

Universal, zero-external-dependency CLI and execution runner leveraging Python 3 standard library and the Chrome DevTools Protocol (CDP).

## Activation Triggers

Activate `chrome-dev-runner` when encountering any of the following operational scenarios:

1. **Visual Browser Debugging**:
   - Inspect local web applications with DevTools auto-opened.
   - Test UI workflows interactively in desktop or mobile viewport modes.
2. **Device & Viewport Emulation**:
   - Verify layout responsiveness on specific mobile devices (Samsung Galaxy A55, iPhone 15) or standard desktop resolutions (1080p).
   - Emulate touch events, screen dimensions, device pixel ratios, and custom User-Agent strings.
3. **Headless Console & Network Diagnostics**:
   - Autonomously audit web applications for JavaScript runtime errors, uncaught exceptions, and console warnings.
   - Detect broken network requests, CORS failures, HTTP 4xx/5xx responses, and blocked assets without heavy framework overhead.
4. **Automated Screenshot Capture**:
   - Capture headless PNG screenshots directly via CDP `Page.captureScreenshot` for visual regressions or artifact generation.
5. **Environment & CDP Connectivity Healthchecks**:
   - Verify Chrome/Chromium installation paths and validate CDP listening ports.

---

## CLI Commands & Syntax

Executable path:
```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py <command> [arguments] [options]
```

### 1. `run`
Launches Chrome configured with the target URL, device preset, and debugging parameters.

```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py run <url> [options]
```

**Options**:
- `--preset <name>`: Apply device emulation preset (`samsung-a55`, `iphone-15`, `desktop-1080p`, `responsive`).
- `--port <int>`: Remote debugging port (default: `9222`).
- `--profile <name>`: Profile directory identifier (e.g., `default`, `isolated`, `test`).
- `--profile-dir <path>`: Explicit filesystem path for Chrome user data directory.
- `--headless`: Run Chrome in headless mode (`--headless=new`).
- `--no-devtools`: Prevent automatic opening of DevTools window in GUI mode.
- `--allow-prod`: Explicitly bypass the Production Guard for public hostnames.
- `--custom-flag <flag>`: Forward arbitrary Chrome flag (can be specified multiple times).

**Example**:
```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py run http://localhost:3000 --preset samsung-a55
```

### 2. `screenshot`
Launches headless Chrome, navigates to the target URL, captures a viewport screenshot via CDP, and saves it locally.

```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py screenshot <url> [options]
```

**Options**:
- `--out <path>`: Output destination path for PNG file (default: `screenshot.png`).
- `--preset <name>`: Emulate device dimensions and user agent.
- `--port <int>`: CDP port (default: `9222`).
- `--profile <name>`: Profile name to use.
- `--profile-dir <path>`: Explicit user data directory.
- `--allow-prod`: Allow public target hostnames.
- `--custom-flag <flag>`: Forward arbitrary Chrome flag.

**Example**:
```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py screenshot http://localhost:5173 --preset iphone-15 --out /tmp/preview.png
```

### 3. `diagnose`
Runs an autonomous diagnostic audit session collecting console logs and network failures, returning an overall verdict.

```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py diagnose <url> [options]
```

**Options**:
- `--preset <name>`: Emulate specific device preset.
- `--port <int>`: CDP port (default: `9222`).
- `--profile <name>`: Profile identifier.
- `--profile-dir <path>`: Explicit profile directory.
- `--screenshot-path <path>`: Optional path to save a screenshot during diagnosis.
- `--json`: Output machine-readable JSON diagnostic report to stdout.
- `--allow-prod`: Permit public target hostnames.
- `--custom-flag <flag>`: Forward arbitrary Chrome flag.

**Verdict States**:
- `PASS`: No runtime exceptions, console errors, or network failures.
- `WARN`: Console warnings present, but no critical exceptions or network failures.
- `FAIL`: Console errors or network request failures detected (exit code 1).
- `ERROR`: Uncaught runtime exceptions or fatal navigation failures (exit code 1).

**Example**:
```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py diagnose http://127.0.0.1:8080 --json
```

### 4. `healthcheck`
Checks local Chrome executable availability and probes for active CDP sessions.

```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py healthcheck [--port <int>]
```

**Example**:
```bash
python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py healthcheck --port 9222
```

---

## Supported Presets

Presets are loaded from `skills/chrome-dev-runner/presets.json`:

| Preset Name | Width | Height | DPR | Mobile | Touch | Target User Agent |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `samsung-a55` | 384 | 854 | 2.8125 | Yes | Yes | Android 14 Chrome Mobile |
| `iphone-15` | 393 | 852 | 3.0 | Yes | Yes | iOS 17 Mobile Safari |
| `desktop-1080p`| 1920 | 1080 | 1.0 | No | No | Linux Desktop Chrome |
| `responsive` | 1280 | 800 | 1.0 | No | No | Default Browser Agent |

Custom presets can be added or updated directly in `presets.json`.

---

## Production Guard & Security Protocol

To prevent accidental execution against live production systems and unauthorized automated scans:

### 1. Host Classification
- **Allowed by Default**:
  - `localhost`, `127.0.0.1`, `::1`
  - Local domain suffix: `*.local`
  - RFC 1918 Private IP subnets (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`)
  - Link-local and loopback addresses
- **Blocked by Default**: Any public IP address or public internet domain (e.g., `google.com`, `example.com`).

### 2. Enforcement & Exit Code 43
- In non-interactive environments (CI/CD pipelines, autonomous subagents, background jobs where `stdin.isatty()` is `False`), access to non-private hosts is immediately aborted with exit code **`43`** (`PROD_GUARD_REJECTED`).
- In interactive shells, the user is presented with an explicit confirmation prompt: `Target URL '...' points to a non-private host. Proceed anyway? [y/N]: `. Declining or aborting exits with code `43`.
- To authorize public host testing programmatically, provide the `--allow-prod` flag:
  ```bash
  python3 skills/chrome-dev-runner/scripts/chrome_dev_runner.py diagnose https://example.com --allow-prod
  ```

### 3. Profile Sandboxing
- Default and ephemeral profiles are isolated in temporary or designated configuration directories (`~/.config/chrome-dev-runner/profiles/<name>` or `/tmp/chrome-dev-runner-<uuid>`).
- Primary personal Chrome profiles and credentials are never attached or modified.
