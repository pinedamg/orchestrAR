package harnesses

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const LineBudgetRule = "line_budget"

var codeExtensions = map[string]bool{
	".go": true, ".py": true, ".ts": true, ".tsx": true,
	".js": true, ".jsx": true, ".rb": true, ".php": true,
	".rs": true, ".java": true, ".dart": true, ".vue": true,
	".svelte": true, ".c": true, ".cpp": true, ".cs": true,
}

var frontendExtensions = map[string]bool{
	".tsx": true, ".jsx": true, ".vue": true, ".svelte": true, ".dart": true,
}

// LineBudgetHarness enforces max file lines, max TSX/UI lines, and legacy delta limits.
type LineBudgetHarness struct {
	cfg domain.LimitsConfig
}

// NewLineBudgetHarness constructs a LineBudgetHarness.
func NewLineBudgetHarness(cfg domain.LimitsConfig) *LineBudgetHarness {
	return &LineBudgetHarness{cfg: cfg}
}

func (h *LineBudgetHarness) Name() string { return LineBudgetRule }

func (h *LineBudgetHarness) Supports(kind domain.EventKind) bool {
	return kind == domain.EventPreWrite || kind == domain.EventCheck
}

func (h *LineBudgetHarness) Evaluate(_ context.Context, ev domain.Event) domain.Decision {
	if ev.VirtualFile == nil || ev.VirtualFile.Path == "" {
		return domain.AllowDecision(LineBudgetRule)
	}
	vf := *ev.VirtualFile
	ext := strings.ToLower(filepath.Ext(vf.Path))
	if !codeExtensions[ext] || isIgnoredPath(vf.Path, h.cfg.IgnorePaths) {
		return domain.AllowDecision(LineBudgetRule)
	}

	limit := h.cfg.MaxFileLines
	if frontendExtensions[ext] && h.cfg.MaxTSXLines > 0 {
		limit = h.cfg.MaxTSXLines
	}
	if limit <= 0 {
		return domain.AllowDecision(LineBudgetRule)
	}

	baseLines := vf.ExistingLines
	isLegacy := vf.Exists && baseLines >= limit
	if ev.Mode == domain.ModeCheck && ev.CWD != "" {
		if headLines, ok := gitHeadLineCount(ev.CWD, vf.Path); ok {
			baseLines = headLines
			isLegacy = headLines >= limit
		}
	}

	if isLegacy {
		delta := vf.ProspectiveLines - baseLines
		if delta > h.cfg.LegacyMaxDeltaLines {
			return domain.DenyDecision(
				LineBudgetRule,
				fmt.Sprintf("legacy file %s grew by +%d lines (max +%d); extract new logic into a smaller module",
					filepath.Base(vf.Path), delta, h.cfg.LegacyMaxDeltaLines),
			)
		}
		return domain.AllowDecision(LineBudgetRule)
	}

	if vf.ProspectiveLines > limit {
		return domain.DenyDecision(
			LineBudgetRule,
			fmt.Sprintf("file %s has %d lines (limit %d); split into cohesive modules",
				filepath.Base(vf.Path), vf.ProspectiveLines, limit),
		)
	}
	return domain.AllowDecision(LineBudgetRule)
}

// IsIgnored reports whether path matches any ignore pattern.
func IsIgnored(path string, patterns []string) bool {
	return isIgnoredPath(path, patterns)
}

func isIgnoredPath(path string, patterns []string) bool {
	norm := filepath.ToSlash(path)
	base := filepath.Base(norm)
	for _, pat := range patterns {
		p := filepath.ToSlash(strings.TrimSpace(pat))
		if p == "" {
			continue
		}
		core := strings.TrimPrefix(strings.TrimSuffix(p, "/**"), "**/")
		if core != "" && strings.Contains(norm, core) {
			return true
		}
		if strings.HasPrefix(p, "**/") {
			if ok, _ := filepath.Match(strings.TrimPrefix(p, "**/"), base); ok {
				return true
			}
		}
		if ok, _ := filepath.Match(p, norm); ok {
			return true
		}
		if ok, _ := filepath.Match(p, base); ok {
			return true
		}
	}
	return false
}

func gitHeadLineCount(cwd, path string) (int, bool) {
	rel := path
	if filepath.IsAbs(path) {
		if r, err := filepath.Rel(cwd, path); err == nil {
			rel = r
		}
	}
	rel = filepath.ToSlash(rel)
	cmd := exec.Command("git", "show", "HEAD:"+rel)
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return 0, false
	}
	return antigravity.CountLines(string(out)), true
}
