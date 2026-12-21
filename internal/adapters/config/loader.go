package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// FindConfigPath walks up from startDir to the repo root (.git) looking for orchestrar.toml.
func FindConfigPath(startDir string) string {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return ""
	}
	for {
		candidate := filepath.Join(dir, ConfigFileName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate
		}
		if _, gitErr := os.Stat(filepath.Join(dir, ".git")); gitErr == nil {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// Load decodes orchestrar.toml on top of DefaultConfig().
// If no config file is found, it returns DefaultConfig(), "", nil.
func Load(startDir string) (domain.Config, string, error) {
	cfg := DefaultConfig()
	cfgPath := FindConfigPath(startDir)
	if cfgPath == "" {
		return cfg, "", nil
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return cfg, cfgPath, fmt.Errorf("read %s: %w", ConfigFileName, err)
	}
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return cfg, cfgPath, fmt.Errorf("parse %s: %w", ConfigFileName, err)
	}
	return cfg, cfgPath, nil
}

// StarterTOML returns a clean starter orchestrar.toml for `orchestrar init`.
func StarterTOML() string {
	return `version = 2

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

# --- Reserved for Phase 2B ---
# [architecture]
# preset = "hexagonal" # hexagonal | clean | custom
`
}
