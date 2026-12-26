// Launcher for the orchestrAR Observability sidecar (pure Node stdlib).
// Finds orchestrar in ../bin/orchestrar, ~/.local/bin/orchestrar, or PATH,
// runs `orchestrar ui` bound to ANTIGRAVITY_SIDECAR_WEB_PORT, and serves a
// lightweight setup page if the binary is not installed yet.

import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { createServer } from "node:http";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const PORT = process.env.ANTIGRAVITY_SIDECAR_WEB_PORT || "4319";
const IS_WIN = process.platform === "win32";
const BIN_NAME = IS_WIN ? "orchestrar.exe" : "orchestrar";
const INSTALL_CMD = "curl -fsSL https://raw.githubusercontent.com/pinedamg/orchestrAR/main/install.sh | sh";

let child = null;
let fallbackServer = null;
let stopping = false;

for (const signal of ["SIGINT", "SIGTERM", "SIGHUP"]) {
  process.on(signal, () => {
    stopping = true;
    if (child) {
      child.kill(signal);
    } else if (fallbackServer) {
      fallbackServer.close(() => process.exit(0));
    } else {
      process.exit(0);
    }
  });
}

function resolveCandidates() {
  const list = [join(HERE, "..", "bin", BIN_NAME)];
  const localBin = IS_WIN
    ? join(homedir(), "AppData", "Local", "orchestrar", BIN_NAME)
    : join(homedir(), ".local", "bin", BIN_NAME);
  if (existsSync(localBin)) {
    list.push(localBin);
  }
  list.push(BIN_NAME);
  return list.filter((p, i) => list.indexOf(p) === i);
}

function renderSetupPage(message) {
  const safeMsg = message.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>orchestrAR Setup</title>
<style>
  :root { color-scheme: light dark; font-family: system-ui, -apple-system, sans-serif; }
  body { margin: 0; min-height: 100vh; display: grid; place-items: center; padding: 24px; background: Canvas; color: CanvasText; }
  .card { max-width: 560px; width: 100%; border: 1px solid color-mix(in srgb, CanvasText 18%, transparent); border-radius: 12px; padding: 24px; }
  h1 { margin: 0 0 8px; font-size: 20px; }
  p { margin: 0 0 14px; line-height: 1.5; opacity: 0.85; }
  pre { margin: 0 0 16px; padding: 12px; border-radius: 8px; background: color-mix(in srgb, CanvasText 8%, transparent); overflow-x: auto; font-size: 13px; }
  button { padding: 8px 16px; border-radius: 8px; border: 1px solid color-mix(in srgb, CanvasText 25%, transparent); background: CanvasText; color: Canvas; font-weight: 600; cursor: pointer; }
</style>
</head>
<body>
  <main class="card">
    <h1>orchestrAR binary not found</h1>
    <p>${safeMsg}</p>
    <pre><code>${INSTALL_CMD}</code></pre>
    <form method="post" action="/retry"><button type="submit">Retry</button></form>
  </main>
</body>
</html>`;
}

function serveSetup(message) {
  if (fallbackServer) return;
  const html = renderSetupPage(message);
  fallbackServer = createServer((req, res) => {
    if (req.method === "POST" && req.url === "/retry") {
      res.writeHead(303, { Location: "/" });
      res.end();
      const srv = fallbackServer;
      fallbackServer = null;
      srv.close(() => launch(resolveCandidates()));
      return;
    }
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    res.end(html);
  });
  fallbackServer.listen(Number(PORT), "127.0.0.1");
}

function launch(candidates, idx = 0) {
  if (stopping) return;
  if (idx >= candidates.length) {
    serveSetup("Install orchestrAR v2 to start the live observability dashboard.");
    return;
  }
  const cmd = candidates[idx];
  const isPath = cmd.includes("/") || cmd.includes("\\");
  if (isPath && !existsSync(cmd)) {
    launch(candidates, idx + 1);
    return;
  }
  const proc = spawn(cmd, ["ui", "--port", PORT], { stdio: "inherit" });
  child = proc;
  proc.once("error", (err) => {
    if (child === proc) child = null;
    if (err && err.code === "ENOENT") {
      launch(candidates, idx + 1);
    } else {
      serveSetup(`Failed to launch ${cmd}: ${err.message}`);
    }
  });
  proc.once("exit", (code) => {
    if (child === proc) child = null;
    if (stopping) process.exit(code ?? 0);
    if (code !== 0) {
      serveSetup(`orchestrar ui exited with code ${code ?? "null"}. Re-run install or retry.`);
    }
  });
}

launch(resolveCandidates());
