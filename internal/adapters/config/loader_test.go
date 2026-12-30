package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestLoadZeroConfigDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("ORCHESTRAR_CONFIG", "")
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

func TestLoadGlobalConfigFallback(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ORCHESTRAR_CONFIG", "")
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	globalPath := filepath.Join(home, ".config", PluginName, ConfigFileName)
	if err := os.MkdirAll(filepath.Dir(globalPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(globalPath, []byte("version = 2\n[limits]\nmax_file_lines = 222\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, gotPath, err := Load(repo)
	if err != nil {
		t.Fatalf("Load global fallback failed: %v", err)
	}
	if gotPath != globalPath || cfg.Limits.MaxFileLines != 222 {
		t.Fatalf("expected global config %s with 222, got %q / %d", globalPath, gotPath, cfg.Limits.MaxFileLines)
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
	if !cfg.Languages.Python.Enabled || !cfg.Languages.Ruby.Enabled || !cfg.Languages.TypeScript.Enabled {
		t.Fatal("expected python, ruby, and typescript enabled in starter TOML")
	}
	if cfg.Architecture.Preset != "off" {
		t.Fatalf("expected starter architecture preset off, got %q", cfg.Architecture.Preset)
	}
}

func TestLoadPhase2BLanguagesAndArchitecture(t *testing.T) {
	dir := t.TempDir()
	raw := `version = 2

[languages.python]
enabled = true
ruff = true
ruff_select = ["E9", "F"]
import_linter = false
required_tools = ["ruff"]

[languages.ruby]
enabled = true
syntax_check = true
rubocop = false
packwerk = true
required_tools = ["ruby"]

[languages.typescript]
enabled = true
linter = "oxlint"
dep_cruiser = true
required_tools = ["oxlint"]

[architecture]
preset = "custom"

[[architecture.layers]]
name = "domain"
paths = ["src/domain/**"]
forbidden_imports = ["infra"]
`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(dir)
	if err != nil {
		t.Fatalf("load error: %v", err)
	}
	if len(cfg.Languages.Python.RuffSelect) != 2 || cfg.Languages.Python.ImportLinter {
		t.Fatalf("unexpected python config: %+v", cfg.Languages.Python)
	}
	if cfg.Languages.Ruby.RuboCop || !cfg.Languages.Ruby.Packwerk {
		t.Fatalf("unexpected ruby config: %+v", cfg.Languages.Ruby)
	}
	if cfg.Languages.TypeScript.Linter != "oxlint" || !cfg.Languages.TypeScript.DepCruiser {
		t.Fatalf("unexpected typescript config: %+v", cfg.Languages.TypeScript)
	}
	if cfg.Architecture.Preset != "custom" || len(cfg.Architecture.Layers) != 1 || cfg.Architecture.Layers[0].Name != "domain" {
		t.Fatalf("unexpected architecture config: %+v", cfg.Architecture)
	}
}

func TestStopMaxRetriesValidationAndNewDefaults(t *testing.T) {
	def := DefaultConfig()
	if !def.AntiCheat.Enabled || !def.AntiCheat.ProtectTests || def.AntiCheat.DefaultLeaseMinutes != DefaultLeaseMinutes {
		t.Fatalf("unexpected anti_cheat defaults: %+v", def.AntiCheat)
	}
	if def.Stop.MaxRetries != DefaultStopRetries || def.Stop.MediumThreshold != DefaultStopMediumThreshold {
		t.Fatalf("unexpected stop defaults: %+v", def.Stop)
	}
	if def.Classifier.Enabled {
		t.Fatal("expected classifier disabled by default")
	}

	cases := []struct {
		retries  int
		wantErr  bool
		wantWarn bool
		warnSub  string
	}{
		{0, false, false, ""},
		{3, false, false, ""},
		{5, false, true, "5"},
		{9, false, true, "9"},
		{10, false, true, "maximum"},
		{-1, true, false, ""},
		{11, true, false, ""},
	}
	for _, tc := range cases {
		cfg := DefaultConfig()
		cfg.Stop.MaxRetries = tc.retries
		warnings, err := Validate(cfg)
		if tc.wantErr && err == nil {
			t.Errorf("retries=%d: expected error, got nil", tc.retries)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("retries=%d: unexpected error: %v", tc.retries, err)
		}
		if tc.wantWarn && len(warnings) == 0 {
			t.Errorf("retries=%d: expected warning, got none", tc.retries)
		}
		if !tc.wantWarn && len(warnings) != 0 {
			t.Errorf("retries=%d: expected no warnings, got %v", tc.retries, warnings)
		}
		if tc.warnSub != "" && len(warnings) > 0 && !containsFold(warnings[0], tc.warnSub) {
			t.Errorf("retries=%d: expected warning containing %q, got %q", tc.retries, tc.warnSub, warnings[0])
		}
	}

	// Verify Load blocks invalid stop.max_retries in orchestrar.toml
	dir := t.TempDir()
	badToml := "version = 2\n[stop]\nmax_retries = 11\n"
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(badToml), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(dir); err == nil {
		t.Fatal("expected Load to fail when stop.max_retries = 11")
	}

	// Verify expanded Validate rejects typos, negative limits, and bad regexes.
	for name, mutate := range map[string]func(*domain.Config){
		"bad_tdd_mode":    func(c *domain.Config) { c.TDD.Mode = "red_lock" },
		"bad_arch_preset": func(c *domain.Config) { c.Architecture.Preset = "hex" },
		"bad_breaker":     func(c *domain.Config) { c.Breaker.Action = "block" },
		"neg_max_lines":   func(c *domain.Config) { c.Limits.MaxFileLines = -5 },
		"bad_deny_regex":  func(c *domain.Config) { c.Safety.DenyPatterns = []string{"[unclosed"} },
	} {
		c := DefaultConfig()
		mutate(&c)
		if _, err := Validate(c); err == nil {
			t.Errorf("%s: expected validation error, got nil", name)
		}
	}

	// Verify LoadFile reads an explicit target file directly.
	explicit := filepath.Join(t.TempDir(), "custom.toml")
	if err := os.WriteFile(explicit, []byte("version = 2\n[limits]\nmax_file_lines = 180\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, _, err := LoadFile(explicit); err != nil || cfg.Limits.MaxFileLines != 180 {
		t.Fatalf("LoadFile failed: cfg=%d err=%v", cfg.Limits.MaxFileLines, err)
	}

	// Explicit ORCHESTRAR_CONFIG pointing to nonexistent path must error.
	t.Setenv("ORCHESTRAR_CONFIG", filepath.Join(t.TempDir(), "missing.toml"))
	if _, _, err := Load(t.TempDir()); err == nil {
		t.Fatal("expected error when explicit ORCHESTRAR_CONFIG does not exist")
	}
}

func containsFold(s, sub string) bool {
	ls := []rune(s)
	lsub := []rune(sub)
	for i := 0; i <= len(ls)-len(lsub); i++ {
		ok := true
		for j := range lsub {
			a, b := ls[i+j], lsub[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
