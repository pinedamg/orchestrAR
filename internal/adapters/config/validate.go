package config

import (
	"fmt"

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
