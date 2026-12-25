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
	TDD          TDDConfig          `toml:"tdd"`
	SpecGate     SpecGateConfig     `toml:"spec_gate"`
	Breaker      BreakerConfig      `toml:"breaker"`
	Architecture ArchitectureConfig `toml:"architecture"`
	AntiCheat    AntiCheatConfig    `toml:"anti_cheat"`
	Stop         StopConfig         `toml:"stop"`
	Classifier   ClassifierConfig   `toml:"classifier"`
	UI           UIConfig           `toml:"ui"`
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
	Go         GoLanguageConfig     `toml:"go"`
	Python     PythonLanguageConfig `toml:"python"`
	Ruby       RubyLanguageConfig   `toml:"ruby"`
	TypeScript TSLanguageConfig     `toml:"typescript"`
}

// GoLanguageConfig configures the Go language adapter.
type GoLanguageConfig struct {
	Enabled       bool     `toml:"enabled"`
	GoFmt         bool     `toml:"gofmt"`
	GoVet         bool     `toml:"go_vet"`
	AstGrep       bool     `toml:"ast_grep"`
	RequiredTools []string `toml:"required_tools"`
}

// PythonLanguageConfig configures the Python language adapter.
type PythonLanguageConfig struct {
	Enabled       bool     `toml:"enabled"`
	Ruff          bool     `toml:"ruff"`
	RuffSelect    []string `toml:"ruff_select"`
	ImportLinter  bool     `toml:"import_linter"`
	AstGrep       bool     `toml:"ast_grep"`
	RequiredTools []string `toml:"required_tools"`
}

// RubyLanguageConfig configures the Ruby language adapter.
type RubyLanguageConfig struct {
	Enabled       bool     `toml:"enabled"`
	SyntaxCheck   bool     `toml:"syntax_check"`
	RuboCop       bool     `toml:"rubocop"`
	Packwerk      bool     `toml:"packwerk"`
	AstGrep       bool     `toml:"ast_grep"`
	RequiredTools []string `toml:"required_tools"`
}

// TSLanguageConfig configures the TypeScript/JavaScript language adapter.
type TSLanguageConfig struct {
	Enabled       bool     `toml:"enabled"`
	Linter        string   `toml:"linter"`
	DepCruiser    bool     `toml:"dep_cruiser"`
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

// TDDConfig configures stateful TDD RED-Lock governance.
type TDDConfig struct {
	Mode                 string   `toml:"mode"`
	RedWindowSeconds     int      `toml:"red_window_seconds"`
	RequireRealFailure   bool     `toml:"require_real_failure"`
	RequireExistingTests bool     `toml:"require_existing_tests"`
	ProdPaths            []string `toml:"prod_paths"`
	TestCommandPatterns  []string `toml:"test_command_patterns"`
	SkipEnv              string   `toml:"skip_env"`
}

// SpecGateConfig configures the BDD Use-Case/Acceptance-Criteria artifact gate.
type SpecGateConfig struct {
	Enabled          bool     `toml:"enabled"`
	Paths            []string `toml:"paths"`
	RequiredSections []string `toml:"required_sections"`
	ProdPaths        []string `toml:"prod_paths"`
	SkipEnv          string   `toml:"skip_env"`
}

// BreakerConfig configures the semantic non-convergence circuit breaker.
type BreakerConfig struct {
	Enabled             bool    `toml:"enabled"`
	SimilarityThreshold float64 `toml:"similarity_threshold"`
	MaxStagnantTurns    int     `toml:"max_stagnant_turns"`
	Action              string  `toml:"action"`
}

// ArchitectureConfig configures deterministic boundary checks between layers.
type ArchitectureConfig struct {
	Preset string          `toml:"preset"`
	Layers []ArchLayerRule `toml:"layers"`
}

// ArchLayerRule defines forbidden import segments for files matching Paths.
type ArchLayerRule struct {
	Name             string   `toml:"name"`
	Paths            []string `toml:"paths"`
	ForbiddenImports []string `toml:"forbidden_imports"`
}

// AntiCheatConfig protects governance configs and test integrity against reward hacking.
type AntiCheatConfig struct {
	Enabled             bool     `toml:"enabled"`
	ProtectedPaths      []string `toml:"protected_paths"`
	ProtectTests        bool     `toml:"protect_tests"`
	BlockSuppressions   bool     `toml:"block_suppressions"`
	BlockAssertionDrop  bool     `toml:"block_assertion_drop"`
	DefaultLeaseMinutes int      `toml:"default_lease_minutes"`
}

// StopConfig configures the adaptive Stop lifecycle verification gate.
type StopConfig struct {
	Enabled         bool     `toml:"enabled"`
	MaxRetries      int      `toml:"max_retries"`
	MediumThreshold int      `toml:"medium_threshold"`
	ContractPaths   []string `toml:"contract_paths"`
}

// ClassifierConfig configures the experimental local rule-injection prefilter/classifier.
type ClassifierConfig struct {
	Enabled   bool   `toml:"enabled"`
	Mode      string `toml:"mode"`
	Command   string `toml:"command"`
	TimeoutMS int    `toml:"timeout_ms"`
}

// UIConfig configures optional human-facing visibility features (zero LLM token cost).
type UIConfig struct {
	SessionBanner bool `toml:"session_banner"`
}
