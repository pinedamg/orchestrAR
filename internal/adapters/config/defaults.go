package config

import "github.com/pinedamg/orchestrAR/internal/core/domain"

const (
	ConfigFileName         = "orchestrar.toml"
	CurrentConfigVersion   = 2
	DefaultMaxFileLines    = 400
	DefaultMaxTSXLines     = 450
	DefaultLegacyMaxDelta  = 30
	DefaultTelemetryMaxMB  = 10
	DefaultHarnessTimeout  = 2000
	DefaultRedWindowSec    = 600
	DefaultBreakerSim      = 0.80
	DefaultBreakerMaxTurns = 3
)

// DefaultConfig returns zero-config defaults used when orchestrar.toml is absent.
func DefaultConfig() domain.Config {
	return domain.Config{
		Version: CurrentConfigVersion,
		Limits: domain.LimitsConfig{
			MaxFileLines:        DefaultMaxFileLines,
			MaxTSXLines:         DefaultMaxTSXLines,
			LegacyMaxDeltaLines: DefaultLegacyMaxDelta,
			IgnorePaths: []string{
				"**/vendor/**",
				"**/node_modules/**",
				"**/.git/**",
				"**/dist/**",
				"**/build/**",
				"**/.next/**",
				"**/*.generated.*",
				"**/*.min.*",
				"**/*.d.ts",
			},
		},
		Safety: domain.SafetyConfig{
			BlockNoVerify:             true,
			BlockForegroundDevServers: true,
			RequireSudoAskpass:        true,
			DenyPatterns: []string{
				`rm -rf /`,
				`git reset --hard`,
				`curl .* \| (ba|z)?sh`,
			},
			ForceAskPatterns: []string{
				`git push .* (main|master)`,
				`prisma migrate`,
				`coolify`,
				`wrangler (deploy|delete)`,
			},
		},
		Languages: domain.LanguagesConfig{
			Go: domain.GoLanguageConfig{
				Enabled:       true,
				GoFmt:         true,
				GoVet:         true,
				AstGrep:       false,
				RequiredTools: []string{"gofmt", "go"},
			},
			Python: domain.PythonLanguageConfig{
				Enabled:       true,
				Ruff:          true,
				RuffSelect:    []string{"E9", "F", "C901", "BLE001", "S110"},
				ImportLinter:  true,
				AstGrep:       false,
				RequiredTools: []string{"ruff"},
			},
			Ruby: domain.RubyLanguageConfig{
				Enabled:       true,
				SyntaxCheck:   true,
				RuboCop:       true,
				Packwerk:      true,
				AstGrep:       false,
				RequiredTools: []string{"ruby"},
			},
			TypeScript: domain.TSLanguageConfig{
				Enabled:       true,
				Linter:        "auto",
				DepCruiser:    true,
				AstGrep:       false,
				RequiredTools: []string{},
			},
		},
		Rules: domain.RulesConfig{
			Enabled: []string{
				"code-as-recipe",
				"solid-dry-kiss",
				"researcher-strict",
			},
		},
		Telemetry: domain.TelemetryConfig{
			Enabled:   true,
			MaxFileMB: DefaultTelemetryMaxMB,
		},
		TDD: domain.TDDConfig{
			Mode:                 "red-lock",
			RedWindowSeconds:     DefaultRedWindowSec,
			RequireRealFailure:   true,
			RequireExistingTests: true,
			ProdPaths:            []string{"cmd/", "internal/", "src/", "app/", "lib/"},
			TestCommandPatterns: []string{
				"go test",
				"pytest",
				"python -m unittest",
				"python3 -m unittest",
				"rspec",
				"bundle exec rspec",
				"vitest",
				"jest",
				"npm test",
				"pnpm test",
				"bun test",
				"cargo test",
			},
			SkipEnv: "SKIP_TDD_RED_LOCK",
		},
		SpecGate: domain.SpecGateConfig{
			Enabled:          false,
			Paths:            []string{"docs/specs/", "docs/plans/"},
			RequiredSections: []string{"Use Cases", "Acceptance Criteria"},
			ProdPaths:        []string{"cmd/", "internal/", "src/", "app/", "lib/"},
			SkipEnv:          "ORCHESTRAR_SKIP_SPEC",
		},
		Breaker: domain.BreakerConfig{
			Enabled:             false,
			SimilarityThreshold: DefaultBreakerSim,
			MaxStagnantTurns:    DefaultBreakerMaxTurns,
			Action:              string(domain.DecisionDeny),
		},
		Architecture: domain.ArchitectureConfig{
			Preset: "off",
		},
		AntiCheat: domain.AntiCheatConfig{
			Enabled: true,
			ProtectedPaths: []string{
				"orchestrar.toml",
				".agents/hooks.json",
				"hooks.json",
				"lefthook.yml",
				".github/workflows/**",
			},
			ProtectTests:        true,
			BlockSuppressions:   true,
			BlockAssertionDrop:  true,
			DefaultLeaseMinutes: DefaultLeaseMinutes,
		},
		Stop: domain.StopConfig{
			Enabled:         true,
			MaxRetries:      DefaultStopRetries,
			MediumThreshold: DefaultStopMediumThreshold,
			ContractPaths: []string{
				"**/domain/**",
				"**/ports/**",
				"orchestrar.toml",
				"go.mod",
				"pyproject.toml",
				"package.json",
				"Gemfile",
			},
		},
		Classifier: domain.ClassifierConfig{
			Enabled:   false,
			Mode:      "off",
			TimeoutMS: DefaultClassifierTimeoutMS,
		},
		UI: domain.UIConfig{
			SessionBanner: false,
		},
	}
}
