package config

import "github.com/pinedamg/orchestrAR/internal/core/domain"

const (
	ConfigFileName        = "orchestrar.toml"
	CurrentConfigVersion  = 2
	DefaultMaxFileLines   = 400
	DefaultMaxTSXLines    = 450
	DefaultLegacyMaxDelta = 30
	DefaultTelemetryMaxMB = 10
	DefaultHarnessTimeout = 2000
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
			Mode: "off",
		},
		Breaker: domain.BreakerConfig{
			Enabled:             false,
			SimilarityThreshold: 0.80,
		},
	}
}
