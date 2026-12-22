package python

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/languages/common"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	AdapterName      = "python"
	ruleRuff         = "python:ruff"
	ruleImportLinter = "python:import-linter"
	ruleAstGrep      = "python:ast-grep"
)

// Adapter implements ports.LanguageAdapter for Python repositories.
type Adapter struct {
	cfg domain.PythonLanguageConfig
}

// NewAdapter constructs a Python LanguageAdapter.
func NewAdapter(cfg domain.PythonLanguageConfig) *Adapter {
	return &Adapter{cfg: cfg}
}

func (a *Adapter) Name() string { return AdapterName }

func (a *Adapter) Detect(repoRoot string) bool {
	if !a.cfg.Enabled {
		return false
	}
	return common.HasAnyFile(repoRoot, "pyproject.toml", "setup.py", "requirements.txt")
}

func (a *Adapter) TestCommand() []string {
	return []string{"pytest"}
}

func (a *Adapter) PreWrite(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	if !a.cfg.Enabled || !common.HasExtension(vf.Path, ".py", ".pyi") {
		return domain.AllowDecision(AdapterName)
	}

	var results []domain.Decision
	if a.cfg.Ruff {
		results = append(results, a.runRuff(ctx, vf, mode))
	}
	if a.cfg.AstGrep {
		results = append(results, common.RunAstGrepVirtual(ctx, AdapterName, ruleAstGrep, vf, mode, a.cfg.RequiredTools))
	}
	return domain.MergeDecisions(results)
}

func (a *Adapter) ArchCheck(ctx context.Context, repoRoot string) domain.Decision {
	if !a.cfg.Enabled || !a.cfg.ImportLinter || !hasImportLinterConfig(repoRoot) {
		return domain.AllowDecision(ruleImportLinter)
	}
	bin := common.FindBinary("lint-imports")
	if bin == "" {
		return common.MissingToolDecision(AdapterName, "lint-imports", domain.ModeCheck, a.cfg.RequiredTools)
	}
	out, err := common.RunDirTool(ctx, bin, nil, repoRoot)
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		return domain.DenyDecision(ruleImportLinter, fmt.Sprintf("lint-imports failed: %s", msg))
	}
	return domain.AllowDecision(ruleImportLinter)
}

func (a *Adapter) runRuff(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	bin := common.FindBinary("ruff")
	if bin == "" {
		return common.MissingToolDecision(AdapterName, "ruff", mode, a.cfg.RequiredTools)
	}
	args := []string{"check", "--no-cache", "--output-format", "concise"}
	if len(a.cfg.RuffSelect) > 0 {
		args = append(args, "--select", strings.Join(a.cfg.RuffSelect, ","))
	}
	filename := vf.Path
	if filename == "" {
		filename = "virtual.py"
	}
	args = append(args, "--stdin-filename", filename, "-")

	out, err := common.RunStdinTool(ctx, bin, args, vf.Content)
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		return domain.DenyDecision(ruleRuff, fmt.Sprintf("ruff failed on %s: %s", filepath.Base(filename), msg))
	}
	return domain.AllowDecision(ruleRuff)
}

func hasImportLinterConfig(repoRoot string) bool {
	if common.HasAnyFile(repoRoot, ".importlinter") {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, "pyproject.toml"))
	if err != nil {
		return false
	}
	return strings.Contains(string(raw), "[tool.importlinter]")
}
