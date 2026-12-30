package golang

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/languages/common"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	AdapterName = "go"
	ruleGoFmt   = "go:gofmt"
	ruleGoVet   = "go:vet"
	ruleAstGrep = "go:ast-grep"
)

// Adapter implements ports.LanguageAdapter for Go repositories.
type Adapter struct {
	cfg domain.GoLanguageConfig
}

// NewAdapter constructs a Go LanguageAdapter.
func NewAdapter(cfg domain.GoLanguageConfig) *Adapter {
	return &Adapter{cfg: cfg}
}

func (a *Adapter) Name() string { return AdapterName }

func (a *Adapter) Detect(repoRoot string) bool {
	if !a.cfg.Enabled {
		return false
	}
	return len(goModuleRoots(repoRoot)) > 0
}

func (a *Adapter) TestCommand() []string {
	return []string{"go", "test", "-count=1", "./..."}
}

func (a *Adapter) PreWrite(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	if !a.cfg.Enabled || !common.HasExtension(vf.Path, ".go") {
		return domain.AllowDecision(AdapterName)
	}

	var results []domain.Decision
	if a.cfg.GoFmt {
		results = append(results, a.runGoFmt(ctx, vf, mode))
	}
	results = append(results, runGoASTRules(vf))
	if a.cfg.AstGrep {
		results = append(results, common.RunAstGrepVirtual(ctx, AdapterName, ruleAstGrep, vf, mode, a.cfg.RequiredTools))
	}
	return domain.MergeDecisions(results)
}

func (a *Adapter) ArchCheck(ctx context.Context, repoRoot string) domain.Decision {
	if !a.cfg.Enabled || !a.cfg.GoVet {
		return domain.AllowDecision(ruleGoVet)
	}
	goBin := findBinary("go")
	if goBin == "" {
		return a.missingTool("go", domain.ModeCheck)
	}
	modRoots := goModuleRoots(repoRoot)
	for _, modDir := range modRoots {
		cmd := exec.CommandContext(ctx, goBin, "vet", "./...")
		cmd.Dir = modDir
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(out.String())
			if msg == "" {
				msg = err.Error()
			}
			return domain.DenyDecision(ruleGoVet, fmt.Sprintf("go vet failed (%s): %s", filepath.Base(modDir), msg))
		}
	}
	return domain.AllowDecision(ruleGoVet)
}

func goModuleRoots(repoRoot string) []string {
	if common.HasAnyFile(repoRoot, "go.mod") {
		return []string{repoRoot}
	}
	entries, err := os.ReadDir(repoRoot)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules" || e.Name() == "vendor" {
			continue
		}
		sub := filepath.Join(repoRoot, e.Name())
		if common.HasAnyFile(sub, "go.mod") {
			out = append(out, sub)
		}
	}
	return out
}

func (a *Adapter) runGoFmt(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	gofmtBin := findBinary("gofmt")
	if gofmtBin == "" {
		return a.missingTool("gofmt", mode)
	}
	cmd := exec.CommandContext(ctx, gofmtBin)
	cmd.Stdin = strings.NewReader(vf.Content)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return domain.DenyDecision(ruleGoFmt, fmt.Sprintf("gofmt syntax error in %s: %s", filepath.Base(vf.Path), detail))
	}
	reason := fmt.Sprintf("file %s is not gofmt-formatted", filepath.Base(vf.Path))
	if stdout.String() != vf.Content {
		return common.WarnOrDeny(ruleGoFmt, reason, mode)
	}
	return domain.AllowDecision(ruleGoFmt)
}

func (a *Adapter) missingTool(tool string, mode domain.ExecutionMode) domain.Decision {
	return common.MissingToolDecision(AdapterName, tool, mode, a.cfg.RequiredTools)
}

func findBinary(name string) string {
	return common.FindBinary(name)
}
