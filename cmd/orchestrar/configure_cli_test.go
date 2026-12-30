package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallWithPresetAndHarnessesFlags(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, "bin")
	dataDir := filepath.Join(home, "data")
	t.Setenv("HOME", home)
	t.Setenv("ORCHESTRAR_CONFIG", "")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	code := run([]string{
		"--data-dir", dataDir,
		"install",
		"--host", "claude",
		"--bin-dir", binDir,
		"--preset", "strict",
		"--harnesses", "shell_safety,anti_cheat_guard,arch_layers",
	}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("install failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	cfgPath := filepath.Join(home, ".config", "orchestrar", "orchestrar.toml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected global config at %s: %v", cfgPath, err)
	}
	content := string(raw)
	if !strings.Contains(content, "max_file_lines = 0") || !strings.Contains(content, "preset = 'hexagonal'") {
		t.Fatalf("unexpected saved global config:\n%s", content)
	}
	if !strings.Contains(out.String(), cfgPath) {
		t.Fatalf("expected config_path printed in stdout, got:\n%s", out.String())
	}
}

func TestConfigureCommandNonInteractivePreset(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ORCHESTRAR_CONFIG", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"configure", "--preset", "minimal"}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("configure --preset minimal failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	cfgPath := filepath.Join(home, ".config", "orchestrar", "orchestrar.toml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("expected config written to %s: %v", cfgPath, err)
	}
	if !strings.Contains(string(raw), "mode = 'off'") {
		t.Fatalf("expected TDD mode=off in minimal preset:\n%s", string(raw))
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"configure", "--preset", "bogus"}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatal("expected exit 1 for bogus configure preset")
	}
}

func TestConfigureFailsLoudlyOnMalformedConfigAndCreatesBackup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ORCHESTRAR_CONFIG", "")
	cfgDir := filepath.Join(home, ".config", "orchestrar")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "orchestrar.toml")
	malformed := "version = 999\n[broken\n"
	if err := os.WriteFile(cfgPath, []byte(malformed), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"configure", "--preset", "minimal"}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected non-zero exit on malformed existing config, got out=%q", out.String())
	}
	afterBad, _ := os.ReadFile(cfgPath)
	if string(afterBad) != malformed {
		t.Fatalf("malformed config must not be overwritten, got:\n%s", string(afterBad))
	}

	// Now write valid existing config and verify .bak is created on first update and preserved on second.
	original := "version = 2\n[tdd]\nmode = 'red-lock'\n"
	if err := os.WriteFile(cfgPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"configure", "--preset", "minimal"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("configure failed: code=%d err=%q", code, errBuf.String())
	}
	bakPath := cfgPath + ".bak"
	bak, err := os.ReadFile(bakPath)
	if err != nil {
		t.Fatalf("expected backup file at %s: %v", bakPath, err)
	}
	if string(bak) != original {
		t.Fatalf("backup mismatch: got %q want %q", string(bak), original)
	}
	if code := run([]string{"configure", "--preset", "default"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("second configure failed: code=%d err=%q", code, errBuf.String())
	}
	bak2, err := os.ReadFile(bakPath)
	if err != nil || string(bak2) != original {
		t.Fatalf("existing .bak should not be overwritten, got %q (err=%v)", string(bak2), err)
	}
}

func TestInstallAndConfigureMissingFlagValues(t *testing.T) {
	cases := [][]string{
		{"configure", "--preset"},
		{"configure", "--harnesses"},
		{"install", "--host"},
		{"install", "--preset"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := run(args, strings.NewReader(""), &out, &errBuf)
			if code == 0 {
				t.Fatalf("expected non-zero exit for %v", args)
			}
			if !strings.Contains(errBuf.String(), "requires a value") {
				t.Fatalf("expected 'requires a value' for %v, got stderr=%q", args, errBuf.String())
			}
		})
	}
}
