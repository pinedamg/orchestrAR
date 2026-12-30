package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// ResolveGlobalConfigPath returns ~/.config/orchestrar/orchestrar.toml (or $ORCHESTRAR_CONFIG).
func ResolveGlobalConfigPath() string {
	if env := strings.TrimSpace(os.Getenv("ORCHESTRAR_CONFIG")); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", PluginName, ConfigFileName)
}

// FindConfigPath walks up from startDir to the repo root (.git) looking for orchestrar.toml,
// falling back to the global user config (~/.config/orchestrar/orchestrar.toml) if present.
func FindConfigPath(startDir string) string {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return findGlobalConfigIfExists()
	}
	for {
		candidate := filepath.Join(dir, ConfigFileName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate
		}
		if _, gitErr := os.Stat(filepath.Join(dir, ".git")); gitErr == nil {
			return findGlobalConfigIfExists()
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return findGlobalConfigIfExists()
		}
		dir = parent
	}
}

func findGlobalConfigIfExists() string {
	p := ResolveGlobalConfigPath()
	if p == "" {
		return ""
	}
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return p
	}
	return ""
}

// Load decodes orchestrar.toml on top of DefaultConfig() and validates constraints.
// If no config file is found, it returns DefaultConfig(), "", nil.
func Load(startDir string) (domain.Config, string, error) {
	cfg, cfgPath, _, err := LoadWithWarnings(startDir)
	return cfg, cfgPath, err
}

// LoadFile decodes and validates a specific orchestrar.toml file on top of DefaultConfig().
func LoadFile(path string) (domain.Config, []string, error) {
	cfg := DefaultConfig()
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, nil, err
	}
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return cfg, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	warnings, err := Validate(cfg)
	if err != nil {
		return cfg, warnings, err
	}
	return cfg, warnings, nil
}

// LoadWithWarnings decodes orchestrar.toml, validates constraints, and returns any
// non-blocking configuration warnings alongside the resolved config and path.
func LoadWithWarnings(startDir string) (domain.Config, string, []string, error) {
	cfg := DefaultConfig()
	cfgPath := FindConfigPath(startDir)
	if cfgPath == "" {
		if envPath := strings.TrimSpace(os.Getenv("ORCHESTRAR_CONFIG")); envPath != "" {
			return cfg, envPath, nil, fmt.Errorf("ORCHESTRAR_CONFIG %q does not exist", envPath)
		}
		return cfg, "", nil, nil
	}
	loaded, warnings, err := LoadFile(cfgPath)
	return loaded, cfgPath, warnings, err
}

// StarterTOML returns a clean starter orchestrar.toml for `orchestrar init`.
func StarterTOML() string {
	return StarterTOMLWithPreset("off")
}

// StarterTOMLWithPreset returns a starter orchestrar.toml configured with the chosen architecture preset.
func StarterTOMLWithPreset(preset string) string {
	if preset == "" {
		preset = "off"
	}
	return fmt.Sprintf(`#:schema ./schemas/orchestrar.schema.json
version = 2

[limits]
max_file_lines = 300
max_tsx_lines = 450
legacy_max_delta_lines = 30
ignore_paths = ["**/vendor/**", "**/node_modules/**", "**/.git/**", "**/dist/**", "**/*.generated.*"]

[safety]
block_no_verify = true
block_foreground_dev_servers = true
require_sudo_askpass = true
deny_patterns = ["rm -rf /", "git reset --hard", "curl .* \\| (ba|z)?sh"]
force_ask_patterns = ["git push .* (main|master)", "prisma migrate", "coolify", "wrangler (deploy|delete)"]

[languages.go]
enabled = true
gofmt = true
go_vet = true
ast_grep = false
required_tools = ["gofmt", "go"]

[languages.python]
enabled = true
ruff = true
ruff_select = ["E9", "F", "C901", "BLE001", "S110"]
import_linter = true
ast_grep = false
required_tools = ["ruff"]

[languages.ruby]
enabled = true
syntax_check = true
rubocop = true
packwerk = true
ast_grep = false
required_tools = ["ruby"]

[languages.typescript]
enabled = true
linter = "auto"                   # auto | biome | oxlint | off
dep_cruiser = true
ast_grep = false
required_tools = []

[rules]
enabled = ["code-as-recipe", "solid-dry-kiss", "researcher-strict"]

[tdd]
mode = "red-lock"                # off | red-lock
red_window_seconds = 600
require_real_failure = true
require_existing_tests = true
prod_paths = ["cmd/", "internal/", "src/", "app/", "lib/"]
skip_env = "SKIP_TDD_RED_LOCK"

[spec_gate]
enabled = false
paths = ["docs/specs/", "docs/plans/"]
required_sections = ["Use Cases", "Acceptance Criteria"]
prod_paths = ["cmd/", "internal/", "src/", "app/", "lib/"]
skip_env = "ORCHESTRAR_SKIP_SPEC"

[breaker]
enabled = false
similarity_threshold = 0.80
max_stagnant_turns = 3
action = "deny"                  # deny | warn

# [[harnesses.external]]
# name = "custom-example"
# enabled = false
# events = ["pre_write"]
# command = "./scripts/my-gate.sh"
# timeout_ms = 2000

[telemetry]
enabled = true
max_file_mb = 10

[architecture]
preset = %q                   # off | hexagonal | clean | custom

[anti_cheat]
enabled = true
protected_paths = ["orchestrar.toml", ".agents/hooks.json", "hooks.json", "lefthook.yml", ".github/workflows/**"]
protect_tests = true
block_suppressions = true
block_assertion_drop = true
default_lease_minutes = 15

[stop]
enabled = true
max_retries = 3                  # 0..10 (5..9 warn, 10 max warn)
medium_threshold = 3

[classifier]
enabled = false
mode = "off"                     # off | prefilter | sidecar
timeout_ms = 500
`, preset)
}
