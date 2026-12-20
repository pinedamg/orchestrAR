package domain

// Config is the root configuration decoded from orchestrar.toml.
type Config struct {
	Version      int                `toml:"version"`
	Limits       LimitsConfig       `toml:"limits"`
	Safety       SafetyConfig       `toml:"safety"`
	Languages    LanguagesConfig    `toml:"languages"`
	Rules        RulesConfig        `toml:"rules"`
	Harnesses    HarnessesConfig    `toml:"harnesses"`
	Telemetry    TelemetryConfig    `toml:"telemetry"`
	TDD          TDDConfig          `toml:"tdd"`          // Reserved Phase 2
	SpecGate     SpecGateConfig     `toml:"spec_gate"`    // Reserved Phase 2
	Breaker      BreakerConfig      `toml:"breaker"`      // Reserved Phase 2
	Architecture ArchitectureConfig `toml:"architecture"` // Reserved Phase 2
}

// LimitsConfig defines line-count budgets for code files.
type LimitsConfig struct {
	MaxFileLines        int      `toml:"max_file_lines"`
	MaxTSXLines         int      `toml:"max_tsx_lines"`
	LegacyMaxDeltaLines int      `toml:"legacy_max_delta_lines"`
	IgnorePaths         []string `toml:"ignore_paths"`
}

// SafetyConfig defines shell command safety rules.
type SafetyConfig struct {
	BlockNoVerify             bool     `toml:"block_no_verify"`
	BlockForegroundDevServers bool     `toml:"block_foreground_dev_servers"`
	RequireSudoAskpass        bool     `toml:"require_sudo_askpass"`
	DenyPatterns              []string `toml:"deny_patterns"`
	ForceAskPatterns          []string `toml:"force_ask_patterns"`
}

// LanguagesConfig groups language-specific adapter settings.
type LanguagesConfig struct {
	Go GoLanguageConfig `toml:"go"`
}

// GoLanguageConfig configures the Go language adapter.
type GoLanguageConfig struct {
	Enabled       bool     `toml:"enabled"`
	GoFmt         bool     `toml:"gofmt"`
	GoVet         bool     `toml:"go_vet"`
	AstGrep       bool     `toml:"ast_grep"`
	RequiredTools []string `toml:"required_tools"`
}

// RulesConfig controls which embedded semantic rule snippets sync into .agents/rules/.
type RulesConfig struct {
	Enabled []string `toml:"enabled"`
}

// HarnessesConfig lists user-defined external harnesses.
type HarnessesConfig struct {
	External []ExternalHarnessConfig `toml:"external"`
}

// ExternalHarnessConfig describes a single external stdin/stdout harness command.
type ExternalHarnessConfig struct {
	Name      string   `toml:"name"`
	Enabled   bool     `toml:"enabled"`
	Events    []string `toml:"events"`
	Command   string   `toml:"command"`
	TimeoutMS int      `toml:"timeout_ms"`
}

// TelemetryConfig configures the append-only JSONL telemetry sink.
type TelemetryConfig struct {
	Enabled   bool `toml:"enabled"`
	MaxFileMB int  `toml:"max_file_mb"`
}

// TDDConfig is reserved for Phase 2 (red-lock / mutation modes).
type TDDConfig struct {
	Mode string `toml:"mode"`
}

// SpecGateConfig is reserved for Phase 2 (Use Cases / User Journeys gate).
type SpecGateConfig struct {
	Enabled bool     `toml:"enabled"`
	Paths   []string `toml:"paths"`
}

// BreakerConfig is reserved for Phase 2 (semantic loop circuit breaker).
type BreakerConfig struct {
	Enabled             bool    `toml:"enabled"`
	SimilarityThreshold float64 `toml:"similarity_threshold"`
}

// ArchitectureConfig is reserved for Phase 2 (hexagonal / clean presets).
type ArchitectureConfig struct {
	Preset string `toml:"preset"`
}
