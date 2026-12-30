package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, dataDir string, args ...string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	full := append([]string{"--data-dir", dataDir}, args...)
	code := run(full, strings.NewReader(""), &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func TestInstallAndUninstallClaudeCodex(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	mockPath := t.TempDir()
	dataDir := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", mockPath)

	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}

	preClaude := `{
  "hooks": {
    "PreToolUse": [
      {"matcher": "UserTool", "hooks": [{"type": "command", "command": "echo user-claude"}]}
    ]
  }
}`
	preCodex := `{
  "hooks": {
    "PreToolUse": [
      {"matcher": "UserTool", "hooks": [{"type": "command", "command": "echo user-codex"}]}
    ]
  }
}`
	claudeSettings := filepath.Join(claudeDir, "settings.json")
	codexHooks := filepath.Join(codexDir, "hooks.json")
	if err := os.WriteFile(claudeSettings, []byte(preClaude), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexHooks, []byte(preCodex), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLI(t, dataDir, "install", "--host", "claude,codex", "--bin-dir", binDir)
	if code != 0 {
		t.Fatalf("install failed: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "trusted") && !strings.Contains(stdout, "Codex") {
		t.Fatalf("expected Codex trust note in stdout, got:\n%s", stdout)
	}
	if !strings.Contains(stdout, "backup") {
		t.Fatalf("expected backup path in stdout, got:\n%s", stdout)
	}

	// Verify ~/.claude/settings.json has Bash|Monitor and onFailure: block.
	rawClaude, err := os.ReadFile(claudeSettings)
	if err != nil {
		t.Fatal(err)
	}
	claudeStr := string(rawClaude)
	if !strings.Contains(claudeStr, "Bash|Monitor") || !strings.Contains(claudeStr, `"onFailure": "block"`) {
		t.Fatalf("unexpected claude settings.json:\n%s", claudeStr)
	}
	if !strings.Contains(claudeStr, "echo user-claude") {
		t.Fatalf("user hook lost in claude settings.json:\n%s", claudeStr)
	}
	if _, err := os.Stat(claudeSettings + ".bak"); err != nil {
		t.Fatalf("expected claude backup file: %v", err)
	}

	// Verify ~/.claude/plugins/orchestrar/.claude-plugin/plugin.json omits $schema.
	claudeManifestPath := filepath.Join(claudeDir, "plugins", "orchestrar", ".claude-plugin", "plugin.json")
	rawManifest, err := os.ReadFile(claudeManifestPath)
	if err != nil {
		t.Fatalf("missing claude plugin.json: %v", err)
	}
	if strings.Contains(string(rawManifest), "$schema") {
		t.Fatalf("claude plugin.json must omit $schema, got:\n%s", string(rawManifest))
	}

	// Verify ~/.codex/hooks.json has $schema 1.1.0 and backup exists.
	rawCodex, err := os.ReadFile(codexHooks)
	if err != nil {
		t.Fatal(err)
	}
	var codexDoc map[string]any
	if err := json.Unmarshal(rawCodex, &codexDoc); err != nil {
		t.Fatalf("invalid codex hooks.json: %v", err)
	}
	schema, _ := codexDoc["$schema"].(string)
	if !strings.Contains(schema, "1.1.0") {
		t.Fatalf("expected codex $schema 1.1.0, got %q", schema)
	}
	if _, err := os.Stat(codexHooks + ".bak"); err != nil {
		t.Fatalf("expected codex backup file: %v", err)
	}

	// Uninstall removes managed entries while preserving user hooks.
	code, _, stderr = runCLI(t, dataDir, "uninstall", "--host", "claude,codex", "--bin-dir", binDir)
	if code != 0 {
		t.Fatalf("uninstall failed: code=%d stderr=%s", code, stderr)
	}
	afterClaude, _ := os.ReadFile(claudeSettings)
	if !strings.Contains(string(afterClaude), "echo user-claude") || strings.Contains(string(afterClaude), "orchestrar") {
		t.Fatalf("unexpected claude settings.json after uninstall:\n%s", string(afterClaude))
	}
	afterCodex, _ := os.ReadFile(codexHooks)
	if !strings.Contains(string(afterCodex), "echo user-codex") || strings.Contains(string(afterCodex), "orchestrar") {
		t.Fatalf("unexpected codex hooks.json after uninstall:\n%s", string(afterCodex))
	}
}

func TestInstallAndUninstallAllHosts(t *testing.T) {
	home := t.TempDir()
	pluginDir := t.TempDir()
	binDir := t.TempDir()
	dataDir := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())

	code, stdout, stderr := runCLI(t, dataDir, "install", "--host", "all", "--plugin-dir", pluginDir, "--bin-dir", binDir)
	if code != 0 {
		t.Fatalf("install --host all failed: code=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"antigravity", "claude", "codex"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("expected host %q in install output:\n%s", want, stdout)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Fatalf("expected claude settings.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "hooks.json")); err != nil {
		t.Fatalf("expected codex hooks.json: %v", err)
	}

	code, _, stderr = runCLI(t, dataDir, "uninstall", "--host", "all", "--plugin-dir", pluginDir, "--bin-dir", binDir)
	if code != 0 {
		t.Fatalf("uninstall --host all failed: code=%d stderr=%s", code, stderr)
	}
}

func TestInstallAndUninstallRejectBogusHost(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	code, _, stderr := runCLI(t, dataDir, "install", "--host", "bogus")
	if code != 1 || !strings.Contains(stderr, "bogus") {
		t.Fatalf("expected exit 1 with bogus host error, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, dataDir, "uninstall", "--host=bogus")
	if code != 1 || !strings.Contains(stderr, "bogus") {
		t.Fatalf("expected exit 1 with bogus host error on uninstall, got code=%d stderr=%q", code, stderr)
	}
}
