package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pinedamg/orchestrAR/internal/adapters/agentplugins"
	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
)

func testBundle() fstest.MapFS {
	return fstest.MapFS{
		"orchestrar.toml": {Data: []byte("[governance]\nmode = \"strict\"\n")},
		"plugin.json":     {Data: []byte(`{"name":"orchestrar"}`)},
	}
}

func testSourceBinary(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "orchestrar-src")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write src binary: %v", err)
	}
	return p
}

func seedUserConfigs(t *testing.T, home string) (claudePath, codexPath string) {
	t.Helper()
	claudePath = filepath.Join(home, ".claude", "settings.json")
	codexPath = filepath.Join(home, ".codex", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(claudePath), 0o755); err != nil {
		t.Fatalf("mkdir .claude: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		t.Fatalf("mkdir .codex: %v", err)
	}
	claudeSeed := `{
  "permissions": {"allow": ["Read"]},
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "echo claude-user"}]}]
  }
}
`
	codexSeed := `{
  "extra": true,
  "hooks": {
    "PreToolUse": [{"hooks": [{"type": "command", "command": "echo codex-user"}]}]
  }
}
`
	if err := os.WriteFile(claudePath, []byte(claudeSeed), 0o644); err != nil {
		t.Fatalf("seed claude: %v", err)
	}
	if err := os.WriteFile(codexPath, []byte(codexSeed), 0o644); err != nil {
		t.Fatalf("seed codex: %v", err)
	}
	return claudePath, codexPath
}

func TestInstallHostsEmptySelection(t *testing.T) {
	_, err := InstallHosts(MultiOptions{HomeDir: t.TempDir()})
	if err == nil {
		t.Fatalf("expected error for empty host list")
	}
}

func TestInstallAndUninstallClaudeOnlyNoGemini(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, ".local", "bin")
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "orchestrar")
	claudePath, _ := seedUserConfigs(t, home)

	res, err := InstallHosts(MultiOptions{
		Hosts:        []hostdetect.HostID{hostdetect.HostClaude},
		PluginDir:    pluginDir,
		BinDir:       binDir,
		HomeDir:      home,
		SourceBinary: testSourceBinary(t),
		Version:      "2.0.0",
		Bundle:       testBundle(),
	})
	if err != nil {
		t.Fatalf("InstallHosts claude: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatalf("claude-only install must not create ~/.gemini, err=%v", err)
	}
	wantBin := filepath.Join(binDir, BinaryName())
	if res.BinPath != wantBin || res.LinkPath != wantBin {
		t.Fatalf("unexpected bin paths: %+v", res)
	}
	if _, err := os.Stat(claudePath + ".bak"); err != nil {
		t.Fatalf("missing claude backup: %v", err)
	}
	raw, _ := os.ReadFile(claudePath)
	for _, needle := range []string{"Bash|Monitor", "Edit|Write", `"onFailure": "block"`, "echo claude-user"} {
		if !strings.Contains(string(raw), needle) {
			t.Errorf("claude settings.json missing %q:\n%s", needle, string(raw))
		}
	}

	manifestPath := filepath.Join(home, ".claude", "plugins", "orchestrar", ".claude-plugin", "plugin.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read claude plugin manifest: %v", err)
	}
	if strings.Contains(string(manifestBytes), "$schema") {
		t.Fatalf("claude plugin.json must NOT contain $schema: %s", string(manifestBytes))
	}

	if _, err := UninstallHosts([]hostdetect.HostID{hostdetect.HostClaude}, pluginDir, binDir, home); err != nil {
		t.Fatalf("UninstallHosts claude: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "plugins", "orchestrar")); !os.IsNotExist(err) {
		t.Fatalf("claude plugin dir should be removed")
	}
	after, _ := os.ReadFile(claudePath)
	if !strings.Contains(string(after), "echo claude-user") || strings.Contains(string(after), "orchestrar hook ") {
		t.Fatalf("unexpected claude settings after uninstall:\n%s", string(after))
	}
}

func TestInstallAndUninstallCodexOnly(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, ".local", "bin")
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "orchestrar")
	_, codexPath := seedUserConfigs(t, home)

	res, err := InstallHosts(MultiOptions{
		Hosts:        []hostdetect.HostID{hostdetect.HostCodex},
		PluginDir:    pluginDir,
		BinDir:       binDir,
		HomeDir:      home,
		SourceBinary: testSourceBinary(t),
		Version:      "2.0.0",
		Bundle:       testBundle(),
	})
	if err != nil {
		t.Fatalf("InstallHosts codex: %v", err)
	}
	if len(res.Results) != 1 || res.Results[0].Note == "" {
		t.Fatalf("expected non-empty codex trust Note, got %+v", res.Results)
	}
	if _, err := os.Stat(codexPath + ".bak"); err != nil {
		t.Fatalf("missing codex backup: %v", err)
	}
	hooksBytes, _ := os.ReadFile(codexPath)
	for _, needle := range []string{agentplugins.HooksSchemaURL, "echo codex-user", "orchestrar hook --pre --format codex"} {
		if !strings.Contains(string(hooksBytes), needle) {
			t.Errorf("codex hooks.json missing %q:\n%s", needle, string(hooksBytes))
		}
	}

	codexPluginDir := filepath.Join(home, ".codex", "plugins", "orchestrar")
	for file, wantSchema := range map[string]string{
		"plugin.json": agentplugins.PluginSchemaURL,
		"hooks.json":  agentplugins.HooksSchemaURL,
	} {
		data, err := os.ReadFile(filepath.Join(codexPluginDir, file))
		if err != nil {
			t.Fatalf("read codex %s: %v", file, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatalf("unmarshal codex %s: %v", file, err)
		}
		if doc["$schema"] != wantSchema {
			t.Errorf("codex %s $schema: want %q, got %v", file, wantSchema, doc["$schema"])
		}
	}

	if _, err := UninstallHosts([]hostdetect.HostID{hostdetect.HostCodex}, pluginDir, binDir, home); err != nil {
		t.Fatalf("UninstallHosts codex: %v", err)
	}
	if _, err := os.Stat(codexPluginDir); !os.IsNotExist(err) {
		t.Fatalf("codex plugin dir should be removed")
	}
	after, _ := os.ReadFile(codexPath)
	if !strings.Contains(string(after), "echo codex-user") || strings.Contains(string(after), "orchestrar hook ") {
		t.Fatalf("unexpected codex hooks after uninstall:\n%s", string(after))
	}
}

func TestInstallAndUninstallAllHosts(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, ".local", "bin")
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "orchestrar")
	claudePath, codexPath := seedUserConfigs(t, home)

	allHosts := []hostdetect.HostID{hostdetect.HostAntigravity, hostdetect.HostClaude, hostdetect.HostCodex}
	res, err := InstallHosts(MultiOptions{
		Hosts:        allHosts,
		PluginDir:    pluginDir,
		BinDir:       binDir,
		HomeDir:      home,
		SourceBinary: testSourceBinary(t),
		Version:      "2.0.0",
		Bundle:       testBundle(),
	})
	if err != nil {
		t.Fatalf("InstallHosts all: %v", err)
	}
	if len(res.Results) != 3 {
		t.Fatalf("expected 3 host results, got %d", len(res.Results))
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "installed_version.json")); err != nil {
		t.Fatalf("antigravity manifest missing: %v", err)
	}

	if _, err := UninstallHosts(allHosts, pluginDir, binDir, home); err != nil {
		t.Fatalf("UninstallHosts all: %v", err)
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Fatalf("antigravity plugin dir should be removed")
	}
	claudeAfter, _ := os.ReadFile(claudePath)
	codexAfter, _ := os.ReadFile(codexPath)
	if !strings.Contains(string(claudeAfter), "echo claude-user") || !strings.Contains(string(codexAfter), "echo codex-user") {
		t.Fatalf("user hooks lost after uninstall all")
	}
	if strings.Contains(string(claudeAfter), "orchestrar hook ") || strings.Contains(string(codexAfter), "orchestrar hook ") {
		t.Fatalf("orchestrAR hooks remained after uninstall all")
	}
}
