package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePluginDataDirPrecedence(t *testing.T) {
	home := t.TempDir()
	cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PLUGIN_DATA", "/tmp/from-env")

	if got := ResolvePluginDataDir("/tmp/from-flag"); got != "/tmp/from-flag" {
		t.Fatalf("expected override to win, got %q", got)
	}
	if got := ResolvePluginDataDir(""); got != "/tmp/from-env" {
		t.Fatalf("expected PLUGIN_DATA env to win, got %q", got)
	}

	t.Setenv("PLUGIN_DATA", "")
	want := filepath.Join(cliDir, "plugin_data", PluginName)
	if got := ResolvePluginDataDir(""); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestResolveRepoRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ResolveRepoRoot(nested); got != root {
		t.Fatalf("got %q, want %q", got, root)
	}
}
