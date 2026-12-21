package harnesses

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const RuleBDDSpecGate = "bdd_spec_gate"

// BDDSpecGateHarness requires an accepted spec with required markdown headings
// before creating brand-new production files.
type BDDSpecGateHarness struct {
	cfg         domain.SpecGateConfig
	ignorePaths []string
}

// NewBDDSpecGateHarness constructs a BDDSpecGateHarness.
func NewBDDSpecGateHarness(cfg domain.SpecGateConfig, ignorePaths []string) *BDDSpecGateHarness {
	return &BDDSpecGateHarness{cfg: cfg, ignorePaths: ignorePaths}
}

func (h *BDDSpecGateHarness) Name() string { return RuleBDDSpecGate }

func (h *BDDSpecGateHarness) Supports(kind domain.EventKind) bool {
	return h.cfg.Enabled && kind == domain.EventPreWrite
}

func (h *BDDSpecGateHarness) Evaluate(_ context.Context, ev domain.Event) domain.Decision {
	if !h.cfg.Enabled || ev.Mode != domain.ModeHook || ev.VirtualFile == nil || ev.VirtualFile.Exists {
		return domain.AllowDecision(RuleBDDSpecGate)
	}
	if skipKey := strings.TrimSpace(h.cfg.SkipEnv); skipKey != "" {
		if val := strings.TrimSpace(os.Getenv(skipKey)); val != "" && val != "0" {
			return domain.AllowDecision(RuleBDDSpecGate)
		}
	}

	repoRoot := config.ResolveRepoRoot(ev.CWD)
	rel := relSlash(repoRoot, ev.VirtualFile.Path)
	if isTestFilePath(rel) || isIgnoredPath(rel, h.ignorePaths) || !isInProdPaths(rel, h.cfg.ProdPaths) {
		return domain.AllowDecision(RuleBDDSpecGate)
	}

	if h.hasValidSpec(repoRoot) {
		return domain.AllowDecision(RuleBDDSpecGate)
	}

	skipHint := h.cfg.SkipEnv
	if skipHint == "" {
		skipHint = "ORCHESTRAR_SKIP_SPEC"
	}
	return domain.DenyDecision(
		RuleBDDSpecGate,
		fmt.Sprintf("BDD Spec Gate: add a .md spec under %v containing headings %v before creating %s (or set %s=1)",
			h.cfg.Paths, h.cfg.RequiredSections, filepath.Base(rel), skipHint),
	)
}

func (h *BDDSpecGateHarness) hasValidSpec(repoRoot string) bool {
	headingRes := make([]*regexp.Regexp, 0, len(h.cfg.RequiredSections))
	for _, sec := range h.cfg.RequiredSections {
		clean := strings.TrimSpace(sec)
		if clean == "" {
			continue
		}
		headingRes = append(headingRes, regexp.MustCompile(`(?im)^#{1,6}\s*`+regexp.QuoteMeta(clean)+`\b`))
	}
	if len(headingRes) == 0 {
		return true
	}

	for _, dir := range h.cfg.Paths {
		absDir := dir
		if !filepath.IsAbs(absDir) {
			absDir = filepath.Join(repoRoot, dir)
		}
		info, err := os.Stat(absDir)
		if err != nil || !info.IsDir() {
			continue
		}
		found := false
		_ = filepath.WalkDir(absDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			raw, readErr := os.ReadFile(p)
			if readErr != nil {
				return nil
			}
			if matchesAllHeadings(raw, headingRes) {
				found = true
				return fs.SkipAll
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}

func matchesAllHeadings(content []byte, patterns []*regexp.Regexp) bool {
	for _, re := range patterns {
		if !re.Match(content) {
			return false
		}
	}
	return true
}
