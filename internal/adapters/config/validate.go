package config

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	MinStopRetries             = 0
	DefaultStopRetries         = 3
	WarnStopRetries            = 5
	MaxStopRetries             = 10
	DefaultStopMediumThreshold = 3
	DefaultLeaseMinutes        = 15
	DefaultClassifierTimeoutMS = 500
)

// Validate checks orchestrar.toml semantic constraints and returns non-blocking
// warnings plus any blocking configuration error.
func Validate(cfg domain.Config) ([]string, error) {
	var warnings []string

	if cfg.Limits.MaxFileLines < 0 || cfg.Limits.MaxTSXLines < 0 || cfg.Limits.LegacyMaxDeltaLines < 0 {
		return nil, fmt.Errorf("limits values must be non-negative in %s", ConfigFileName)
	}
	if err := validateEnum("tdd.mode", cfg.TDD.Mode, "", "off", "red-lock"); err != nil {
		return nil, err
	}
	if err := validateEnum("architecture.preset", cfg.Architecture.Preset, "", "off", "hexagonal", "clean", "custom"); err != nil {
		return nil, err
	}
	if err := validateEnum("breaker.action", cfg.Breaker.Action, "", "deny", "warn"); err != nil {
		return nil, err
	}
	if err := validateEnum("languages.typescript.linter", cfg.Languages.TypeScript.Linter, "", "auto", "biome", "oxlint", "off"); err != nil {
		return nil, err
	}
	if err := validateEnum("classifier.mode", cfg.Classifier.Mode, "", "off", "prefilter", "sidecar"); err != nil {
		return nil, err
	}
	for _, pat := range cfg.Safety.DenyPatterns {
		if _, err := regexp.Compile(pat); err != nil {
			return nil, fmt.Errorf("invalid regex in safety.deny_patterns %q: %w", pat, err)
		}
	}
	for _, pat := range cfg.Safety.ForceAskPatterns {
		if _, err := regexp.Compile(pat); err != nil {
			return nil, fmt.Errorf("invalid regex in safety.force_ask_patterns %q: %w", pat, err)
		}
	}

	retries := cfg.Stop.MaxRetries
	if retries < MinStopRetries || retries > MaxStopRetries {
		return nil, fmt.Errorf(
			"stop.max_retries=%d is out of range (allowed: %d..%d); fix [stop].max_retries in %s",
			retries, MinStopRetries, MaxStopRetries, ConfigFileName,
		)
	}
	if retries == MaxStopRetries {
		warnings = append(warnings, fmt.Sprintf(
			"stop.max_retries=%d is the maximum allowed limit; high retry caps can cause slow loops or excessive token spend",
			retries,
		))
	} else if retries >= WarnStopRetries {
		warnings = append(warnings, fmt.Sprintf(
			"stop.max_retries=%d is elevated (recommended default: %d); consider lowering to avoid retry loops",
			retries, DefaultStopRetries,
		))
	}

	return warnings, nil
}

func validateEnum(field, val string, allowed ...string) error {
	norm := strings.ToLower(strings.TrimSpace(val))
	for _, a := range allowed {
		if norm == a {
			return nil
		}
	}
	return fmt.Errorf("%s=%q is invalid (allowed: %s) in %s", field, val, strings.Join(allowed[1:], ", "), ConfigFileName)
}
