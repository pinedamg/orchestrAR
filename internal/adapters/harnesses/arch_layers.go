package harnesses

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const RuleArchLayers = "arch_layers"

var hexagonalPresetLayers = []domain.ArchLayerRule{
	{
		Name:             "domain",
		Paths:            []string{"**/domain/**"},
		ForbiddenImports: []string{"adapters", "adapter", "infra", "infrastructure", "app", "application", "cmd", "delivery", "transport"},
	},
	{
		Name:             "ports",
		Paths:            []string{"**/ports/**"},
		ForbiddenImports: []string{"adapters", "adapter", "infra", "infrastructure", "app", "application", "cmd"},
	},
	{
		Name:             "application",
		Paths:            []string{"**/core/app/**", "**/application/**", "**/usecases/**"},
		ForbiddenImports: []string{"adapters", "adapter", "infra", "infrastructure", "cmd", "delivery"},
	},
}

var cleanPresetLayers = []domain.ArchLayerRule{
	{
		Name:             "entities",
		Paths:            []string{"**/entities/**", "**/domain/**"},
		ForbiddenImports: []string{"usecases", "adapters", "controllers", "gateways", "frameworks", "infra", "infrastructure", "cmd"},
	},
	{
		Name:             "usecases",
		Paths:            []string{"**/usecases/**", "**/application/**"},
		ForbiddenImports: []string{"adapters", "controllers", "gateways", "frameworks", "infra", "infrastructure", "cmd"},
	},
	{
		Name:             "adapters",
		Paths:            []string{"**/adapters/**", "**/controllers/**", "**/gateways/**"},
		ForbiddenImports: []string{"frameworks", "infra", "infrastructure", "cmd"},
	},
}

// ArchLayerHarness enforces cross-layer import boundaries for hexagonal, clean, or custom presets.
type ArchLayerHarness struct {
	layers      []domain.ArchLayerRule
	ignorePaths []string
}

// NewArchLayerHarness constructs an ArchLayerHarness from architecture configuration.
func NewArchLayerHarness(cfg domain.ArchitectureConfig, ignorePaths []string) *ArchLayerHarness {
	return &ArchLayerHarness{
		layers:      resolveArchLayers(cfg),
		ignorePaths: ignorePaths,
	}
}

func (h *ArchLayerHarness) Name() string { return RuleArchLayers }

func (h *ArchLayerHarness) Supports(kind domain.EventKind) bool {
	if len(h.layers) == 0 {
		return false
	}
	return kind == domain.EventPreWrite || kind == domain.EventCheck
}

func (h *ArchLayerHarness) Evaluate(_ context.Context, ev domain.Event) domain.Decision {
	if len(h.layers) == 0 || ev.VirtualFile == nil || ev.VirtualFile.Path == "" {
		return domain.AllowDecision(RuleArchLayers)
	}
	rel := relSlash(ev.CWD, ev.VirtualFile.Path)
	if isTestFilePath(rel) || isIgnoredPath(rel, h.ignorePaths) {
		return domain.AllowDecision(RuleArchLayers)
	}

	imports := extractImports(rel, ev.VirtualFile.Content)
	if len(imports) == 0 {
		return domain.AllowDecision(RuleArchLayers)
	}

	for _, layer := range h.layers {
		if !matchesAnyLayerPath(rel, layer.Paths) {
			continue
		}
		for _, imp := range imports {
			if forbidden, hit := matchesForbiddenImport(imp, layer.ForbiddenImports); hit {
				return domain.DenyDecision(
					RuleArchLayers,
					fmt.Sprintf("architecture violation in layer %q (%s): forbidden import %q (matched %q)",
						layer.Name, filepath.Base(rel), imp, forbidden),
				)
			}
		}
	}
	return domain.AllowDecision(RuleArchLayers)
}

func resolveArchLayers(cfg domain.ArchitectureConfig) []domain.ArchLayerRule {
	preset := strings.ToLower(strings.TrimSpace(cfg.Preset))
	var out []domain.ArchLayerRule
	switch preset {
	case "hexagonal":
		out = append(out, hexagonalPresetLayers...)
	case "clean":
		out = append(out, cleanPresetLayers...)
	case "", "off":
		if len(cfg.Layers) == 0 {
			return nil
		}
	}
	if len(cfg.Layers) > 0 {
		out = append(out, cfg.Layers...)
	}
	return out
}

func matchesAnyLayerPath(relPath string, patterns []string) bool {
	norm := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(relPath), "./"))
	for _, pat := range patterns {
		if matchLayerPath(norm, strings.ToLower(strings.TrimSpace(pat))) {
			return true
		}
	}
	return false
}

func matchLayerPath(norm, pat string) bool {
	p := strings.TrimPrefix(filepath.ToSlash(pat), "./")
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "**/") && strings.HasSuffix(p, "/**") {
		inner := strings.TrimSuffix(strings.TrimPrefix(p, "**/"), "/**")
		return inner != "" && (norm == inner ||
			strings.HasPrefix(norm, inner+"/") ||
			strings.Contains(norm, "/"+inner+"/") ||
			strings.HasSuffix(norm, "/"+inner))
	}
	if strings.HasSuffix(p, "/**") {
		prefix := strings.TrimSuffix(p, "/**")
		return norm == prefix || strings.HasPrefix(norm, prefix+"/")
	}
	ok, _ := filepath.Match(p, norm)
	return ok
}

func matchesForbiddenImport(imp string, forbidden []string) (string, bool) {
	segments := splitImportSegments(imp)
	if len(segments) == 0 {
		return "", false
	}
	for _, f := range forbidden {
		fNorm := strings.ToLower(strings.TrimSpace(f))
		if fNorm == "" {
			continue
		}
		fParts := splitImportSegments(fNorm)
		if containsSubslice(segments, fParts) {
			return f, true
		}
	}
	return "", false
}

func splitImportSegments(raw string) []string {
	cleaned := strings.ReplaceAll(strings.ToLower(raw), "\\", "/")
	parts := strings.FieldsFunc(cleaned, func(r rune) bool {
		return r == '/' || r == '.' || r == ':'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" && p != ".." {
			out = append(out, p)
		}
	}
	return out
}

func containsSubslice(haystack, needle []string) bool {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
