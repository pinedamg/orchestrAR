package ruby

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/pinedamg/orchestrAR/internal/adapters/languages/common"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	AdapterName  = "ruby"
	ruleSyntax   = "ruby:syntax"
	ruleRuboCop  = "ruby:rubocop"
	rulePackwerk = "ruby:packwerk"
	ruleAstGrep  = "ruby:ast-grep"
)

// Adapter implements ports.LanguageAdapter for Ruby repositories.
type Adapter struct {
	cfg domain.RubyLanguageConfig
}

// NewAdapter constructs a Ruby LanguageAdapter.
func NewAdapter(cfg domain.RubyLanguageConfig) *Adapter {
	return &Adapter{cfg: cfg}
}

func (a *Adapter) Name() string { return AdapterName }

func (a *Adapter) Detect(repoRoot string) bool {
	if !a.cfg.Enabled {
		return false
	}
	return common.HasAnyFile(repoRoot, "Gemfile", "Rakefile", ".ruby-version")
}

func (a *Adapter) TestCommand() []string {
	return []string{"bundle", "exec", "rspec"}
}

func (a *Adapter) PreWrite(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	if !a.cfg.Enabled || !isRubyFile(vf.Path) {
		return domain.AllowDecision(AdapterName)
	}

	var results []domain.Decision
	if a.cfg.SyntaxCheck {
		results = append(results, a.runSyntaxCheck(ctx, vf, mode))
	}
	if a.cfg.RuboCop {
		results = append(results, a.runRuboCop(ctx, vf, mode))
	}
	if a.cfg.AstGrep {
		results = append(results, common.RunAstGrepVirtual(ctx, AdapterName, ruleAstGrep, vf, mode, a.cfg.RequiredTools))
	}
	return domain.MergeDecisions(results)
}

func (a *Adapter) ArchCheck(ctx context.Context, repoRoot string) domain.Decision {
	if !a.cfg.Enabled || !a.cfg.Packwerk || !common.HasAnyFile(repoRoot, "packwerk.yml") {
		return domain.AllowDecision(rulePackwerk)
	}
	bin := common.FindBinary("packwerk")
	if bin == "" {
		return common.MissingToolDecision(AdapterName, "packwerk", domain.ModeCheck, a.cfg.RequiredTools)
	}
	out, err := common.RunDirTool(ctx, bin, []string{"check"}, repoRoot)
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		return domain.DenyDecision(rulePackwerk, fmt.Sprintf("packwerk check failed: %s", msg))
	}
	return domain.AllowDecision(rulePackwerk)
}

func (a *Adapter) runSyntaxCheck(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	bin := common.FindBinary("ruby")
	if bin == "" {
		return common.MissingToolDecision(AdapterName, "ruby", mode, a.cfg.RequiredTools)
	}
	out, err := common.RunStdinTool(ctx, bin, []string{"-c", "-"}, vf.Content)
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		return domain.DenyDecision(ruleSyntax, fmt.Sprintf("ruby syntax error in %s: %s", filepath.Base(vf.Path), msg))
	}
	return domain.AllowDecision(ruleSyntax)
}

func (a *Adapter) runRuboCop(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	bin := common.FindBinary("rubocop")
	if bin == "" {
		return common.MissingToolDecision(AdapterName, "rubocop", mode, a.cfg.RequiredTools)
	}
	filename := vf.Path
	if filename == "" {
		filename = "virtual.rb"
	}
	args := []string{"--stdin", filename, "--format", "simple", "--fail-level", "warning"}
	out, err := common.RunStdinTool(ctx, bin, args, vf.Content)
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		return common.WarnOrDeny(ruleRuboCop, fmt.Sprintf("rubocop findings in %s: %s", filepath.Base(filename), msg), mode)
	}
	return domain.AllowDecision(ruleRuboCop)
}

func isRubyFile(path string) bool {
	if common.HasExtension(path, ".rb", ".rake") {
		return true
	}
	base := filepath.Base(path)
	return base == "Gemfile" || base == "Rakefile"
}
