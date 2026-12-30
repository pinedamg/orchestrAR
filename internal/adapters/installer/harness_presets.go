package installer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	PresetDefault = "default"
	PresetMin     = "min"
	PresetMedium  = "medium"
	PresetMax     = "max"
	PresetCustom  = "custom"
)

// DetectPreset returns the preset matching cfg's key fields, or PresetCustom.
func DetectPreset(cfg domain.Config) string {
	for _, p := range []string{PresetDefault, PresetMin, PresetMedium, PresetMax} {
		cand, err := ApplyHarnessPreset(cfg, p)
		if err != nil {
			continue
		}
		if cfg.Limits.MaxFileLines == cand.Limits.MaxFileLines &&
			cfg.Limits.MaxTSXLines == cand.Limits.MaxTSXLines &&
			cfg.Limits.LegacyMaxDeltaLines == cand.Limits.LegacyMaxDeltaLines &&
			cfg.TDD.Mode == cand.TDD.Mode &&
			cfg.Stop.Enabled == cand.Stop.Enabled &&
			cfg.Stop.MaxRetries == cand.Stop.MaxRetries &&
			cfg.Architecture.Preset == cand.Architecture.Preset &&
			cfg.SpecGate.Enabled == cand.SpecGate.Enabled &&
			cfg.Breaker.Enabled == cand.Breaker.Enabled &&
			cfg.Breaker.Action == cand.Breaker.Action {
			return p
		}
	}
	return PresetCustom
}

// ApplyHarnessPreset applies a profile ("default", "min", "medium", "max", or "custom")
// plus legacy aliases ("recommended", "minimal", "strict").
func ApplyHarnessPreset(cfg domain.Config, preset string) (domain.Config, error) {
	def := config.DefaultConfig()
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case PresetDefault, "recommended":
		cfg.Limits = def.Limits
		cfg.Limits.MaxFileLines = 300
		cfg.Safety = def.Safety
		cfg.AntiCheat = def.AntiCheat
		cfg.TDD = def.TDD
		cfg.Stop = def.Stop
		cfg.Architecture.Preset = "off"
		cfg.SpecGate.Enabled = false
		cfg.Breaker.Enabled = false
		return cfg, nil
	case PresetMin, "minimal":
		cfg.Limits.MaxFileLines = 0
		cfg.Limits.MaxTSXLines = 0
		cfg.Safety = def.Safety
		cfg.AntiCheat = def.AntiCheat
		cfg.TDD.Mode = "off"
		cfg.Stop.Enabled = false
		cfg.Architecture.Preset = "off"
		cfg.SpecGate.Enabled = false
		cfg.Breaker.Enabled = false
		return cfg, nil
	case PresetMedium:
		cfg.Limits = def.Limits
		cfg.Limits.MaxFileLines = 300
		cfg.Safety = def.Safety
		cfg.AntiCheat = def.AntiCheat
		cfg.TDD = def.TDD
		cfg.Stop = def.Stop
		cfg.Architecture.Preset = "hexagonal"
		cfg.SpecGate.Enabled = false
		cfg.Breaker.Enabled = true
		cfg.Breaker.Action = "warn"
		return cfg, nil
	case PresetMax, "strict":
		cfg.Limits = def.Limits
		cfg.Limits.MaxFileLines = 250
		cfg.Limits.MaxTSXLines = 350
		cfg.Limits.LegacyMaxDeltaLines = 20
		cfg.Safety = def.Safety
		cfg.AntiCheat = def.AntiCheat
		cfg.TDD = def.TDD
		cfg.Stop = def.Stop
		cfg.Stop.MaxRetries = 2
		cfg.Architecture.Preset = "hexagonal"
		cfg.SpecGate.Enabled = true
		cfg.Breaker.Enabled = true
		cfg.Breaker.Action = "deny"
		return cfg, nil
	case PresetCustom:
		return cfg, nil
	default:
		return cfg, fmt.Errorf("unknown harness preset %q (valid: default, min, medium, max, custom)", preset)
	}
}

// ParseHarnessList parses "all", "none", or a comma-separated list of harness IDs.
func ParseHarnessList(raw string) (map[string]bool, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	specs := BuiltinHarnessSpecs()
	valid := make(map[string]bool, len(specs))
	for _, s := range specs {
		valid[s.ID] = true
	}
	out := make(map[string]bool, len(specs))
	switch trimmed {
	case "", "all":
		for _, s := range specs {
			out[s.ID] = true
		}
		return out, nil
	case "none":
		return out, nil
	}
	for _, part := range strings.Split(trimmed, ",") {
		id := strings.TrimSpace(part)
		if !valid[id] {
			return nil, fmt.Errorf("unknown harness %q", id)
		}
		out[id] = true
	}
	return out, nil
}

// ApplyHarnessSelection enables only harnesses present and true in enabled.
func ApplyHarnessSelection(cfg domain.Config, enabled map[string]bool) domain.Config {
	for _, s := range BuiltinHarnessSpecs() {
		s.SetEnabled(&cfg, enabled[s.ID])
	}
	return cfg
}

// MarshalConfigTOML validates and encodes cfg as clean orchestrar.toml bytes.
func MarshalConfigTOML(cfg domain.Config) ([]byte, error) {
	if cfg.Version == 0 {
		cfg.Version = config.CurrentConfigVersion
	}
	if _, err := config.Validate(cfg); err != nil {
		return nil, err
	}
	data, err := toml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal orchestrar.toml: %w", err)
	}
	header := "#:schema ./schemas/orchestrar.schema.json\n# Managed by orchestrAR install / configure\n\n"
	return append([]byte(header), data...), nil
}

func boolField(key, label, help string, get func(*domain.Config) bool, set func(*domain.Config, bool)) HarnessField {
	return HarnessField{
		Key: key, Label: label, Help: help, Kind: "bool",
		Get: func(c *domain.Config) string { return strconv.FormatBool(get(c)) },
		Set: func(c *domain.Config, raw string) error {
			v, err := strconv.ParseBool(strings.TrimSpace(raw))
			if err != nil {
				return fmt.Errorf("expected true/false")
			}
			set(c, v)
			return nil
		},
	}
}

func intField(key, label, help string, minVal, maxVal int, ptr func(*domain.Config) *int) HarnessField {
	return HarnessField{
		Key: key, Label: label, Help: help, Kind: "int",
		Get: func(c *domain.Config) string { return strconv.Itoa(*ptr(c)) },
		Set: func(c *domain.Config, raw string) error {
			n, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil || n < minVal || n > maxVal {
				return fmt.Errorf("ingresá un entero entre %d y %d", minVal, maxVal)
			}
			*ptr(c) = n
			return nil
		},
	}
}

func floatField(key, label, help string, minVal, maxVal float64, ptr func(*domain.Config) *float64) HarnessField {
	return HarnessField{
		Key: key, Label: label, Help: help, Kind: "float",
		Get: func(c *domain.Config) string { return strconv.FormatFloat(*ptr(c), 'f', 2, 64) },
		Set: func(c *domain.Config, raw string) error {
			f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
			if err != nil || f < minVal || f > maxVal {
				return fmt.Errorf("ingresá un número entre %.1f y %.1f", minVal, maxVal)
			}
			*ptr(c) = f
			return nil
		},
	}
}

func enumField(key, label, help string, opts []string, ptr func(*domain.Config) *string) HarnessField {
	return HarnessField{
		Key: key, Label: label, Help: help, Kind: "enum", Options: opts,
		Get: func(c *domain.Config) string { return *ptr(c) },
		Set: func(c *domain.Config, raw string) error {
			v := strings.TrimSpace(raw)
			for _, o := range opts {
				if o == v {
					*ptr(c) = v
					return nil
				}
			}
			return fmt.Errorf("válidos: %s", strings.Join(opts, "|"))
		},
	}
}

func strField(key, label, help string, ptr func(*domain.Config) *string) HarnessField {
	return HarnessField{
		Key: key, Label: label, Help: help, Kind: "string",
		Get: func(c *domain.Config) string { return *ptr(c) },
		Set: func(c *domain.Config, raw string) error { *ptr(c) = strings.TrimSpace(raw); return nil },
	}
}

func listField(key, label, help string, ptr func(*domain.Config) *[]string) HarnessField {
	return HarnessField{
		Key: key, Label: label, Help: help, Kind: "list",
		Get: func(c *domain.Config) string { return strings.Join(*ptr(c), ", ") },
		Set: func(c *domain.Config, raw string) error {
			var out []string
			for _, part := range strings.Split(raw, ",") {
				if t := strings.TrimSpace(part); t != "" {
					out = append(out, t)
				}
			}
			*ptr(c) = out
			return nil
		},
	}
}

func regexListField(key, label, help string, ptr func(*domain.Config) *[]string) HarnessField {
	return HarnessField{
		Key: key, Label: label, Help: help, Kind: "list",
		Get: func(c *domain.Config) string { return strings.Join(*ptr(c), ", ") },
		Set: func(c *domain.Config, raw string) error {
			var out []string
			for _, part := range splitOutsideBraces(raw) {
				t := strings.TrimSpace(part)
				if t == "" {
					continue
				}
				if _, err := regexp.Compile(t); err != nil {
					return fmt.Errorf("regex inválida %q: %v", t, err)
				}
				out = append(out, t)
			}
			*ptr(c) = out
			return nil
		},
	}
}

func splitOutsideBraces(raw string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, raw[start:i])
				start = i + 1
			}
		}
	}
	return append(out, raw[start:])
}
