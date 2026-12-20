package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadZeroConfigDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, path, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if path != "" {
		t.Fatalf("expected empty path, got %q", path)
	}
	if cfg.Limits.MaxFileLines != DefaultMaxFileLines {
		t.Fatalf("got %d, want %d", cfg.Limits.MaxFileLines, DefaultMaxFileLines)
	}
	if !cfg.Safety.BlockNoVerify {
		t.Fatal("expected block_no_verify default true")
	}
}

func TestLoadOverridesFromParentRepo(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "internal", "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "version = 2\n[limits]\nmax_file_lines = 250\n"
	if err := os.WriteFile(filepath.Join(root, ConfigFileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, path, err := Load(sub)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if path != filepath.Join(root, ConfigFileName) {
		t.Fatalf("unexpected config path: %q", path)
	}
	if cfg.Limits.MaxFileLines != 250 {
		t.Fatalf("got %d, want 250", cfg.Limits.MaxFileLines)
	}
	if cfg.Limits.LegacyMaxDeltaLines != DefaultLegacyMaxDelta {
		t.Fatalf("expected default legacy delta %d, got %d", DefaultLegacyMaxDelta, cfg.Limits.LegacyMaxDeltaLines)
	}
}

func TestStarterTOMLIsValid(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(StarterTOML()), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatalf("starter TOML failed to parse: %v", err)
	}
	if cfg.Limits.MaxFileLines != 300 {
		t.Fatalf("expected starter max_file_lines=300, got %d", cfg.Limits.MaxFileLines)
	}
}
