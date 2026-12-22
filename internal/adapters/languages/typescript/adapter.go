package typescript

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
	AdapterName    = "typescript"
	ruleLinter     = "ts:linter"
	ruleDepCruiser = "ts:depcruise"
	ruleAstGrep    = "ts:ast-grep"
)

var depCruiserConfigs = []string{
	".dependency-cruiser.js",
	".dependency-cruiser.cjs",
	".dependency-cruiser.mjs",
	".dependency-cruiser.json",
}

// Adapter implements ports.LanguageAdapter for TypeScript and JavaScript repositories.
type Adapter struct {
	cfg domain.TSLanguageConfig
}

// NewAdapter constructs a TypeScript LanguageAdapter.
func NewAdapter(cfg domain.TSLanguageConfig) *Adapter {
	return &Adapter{cfg: cfg}
}

func (a *Adapter) Name() string { return AdapterName }

func (a *Adapter) Detect(repoRoot string) bool {
	if !a.cfg.Enabled {
		return false
	}
	return common.HasAnyFile(repoRoot, "tsconfig.json", "package.json")
}

func (a *Adapter) TestCommand() []string {
	return []string{"npm", "test"}
}

func (a *Adapter) PreWrite(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	if !a.cfg.Enabled || !common.HasExtension(vf.Path, ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs") {
		return domain.AllowDecision(AdapterName)
	}

	var results []domain.Decision
	if strings.ToLower(strings.TrimSpace(a.cfg.Linter)) != "off" {
		results = append(results, a.runLinter(ctx, vf, mode))
	}
	if a.cfg.AstGrep {
		results = append(results, common.RunAstGrepVirtual(ctx, AdapterName, ruleAstGrep, vf, mode, a.cfg.RequiredTools))
	}
	return domain.MergeDecisions(results)
}

func (a *Adapter) ArchCheck(ctx context.Context, repoRoot string) domain.Decision {
	if !a.cfg.Enabled || !a.cfg.DepCruiser {
		return domain.AllowDecision(ruleDepCruiser)
	}
	cfgFile := findDepCruiserConfig(repoRoot)
	if cfgFile == "" {
		return domain.AllowDecision(ruleDepCruiser)
	}
	bin := findDepCruiseBinary(repoRoot)
	if bin == "" {
		return common.MissingToolDecision(AdapterName, "depcruise", domain.ModeCheck, a.cfg.RequiredTools)
	}
	target := "."
	if info, err := os.Stat(filepath.Join(repoRoot, "src")); err == nil && info.IsDir() {
		target = "src"
	}
	out, err := common.RunDirTool(ctx, bin, []string{"--config", cfgFile, target}, repoRoot)
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		return domain.DenyDecision(ruleDepCruiser, fmt.Sprintf("depcruise failed: %s", msg))
	}
	return domain.AllowDecision(ruleDepCruiser)
}

func (a *Adapter) runLinter(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	choice := strings.ToLower(strings.TrimSpace(a.cfg.Linter))
	if choice == "" {
		choice = "auto"
	}

	var toolName, bin string
	switch choice {
	case "biome":
		toolName = "biome"
		bin = common.FindBinary("biome")
	case "oxlint":
		toolName = "oxlint"
		bin = common.FindBinary("oxlint")
	case "auto":
		if b := common.FindBinary("biome"); b != "" {
			toolName, bin = "biome", b
		} else if ox := common.FindBinary("oxlint"); ox != "" {
			toolName, bin = "oxlint", ox
		} else {
			toolName = "biome"
		}
	default:
		return domain.AllowDecision(ruleLinter)
	}

	if bin == "" {
		return common.MissingToolDecision(AdapterName, toolName, mode, a.cfg.RequiredTools)
	}

	filename := vf.Path
	if filename == "" {
		filename = "virtual.ts"
	}
	var out string
	var err error
	if toolName == "biome" {
		out, err = common.RunStdinTool(ctx, bin, []string{"lint", "--stdin-file-path=" + filename}, vf.Content)
	} else {
		out, err = common.RunTempFileTool(ctx, bin, nil, vf)
	}
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		low := strings.ToLower(msg)
		if strings.Contains(low, "syntax error") || strings.Contains(low, "parse error") {
			return domain.DenyDecision(ruleLinter, fmt.Sprintf("%s error in %s: %s", toolName, filepath.Base(filename), msg))
		}
		return common.WarnOrDeny(ruleLinter, fmt.Sprintf("%s findings in %s: %s", toolName, filepath.Base(filename), msg), mode)
	}
	return domain.AllowDecision(ruleLinter)
}

func findDepCruiserConfig(repoRoot string) string {
	for _, c := range depCruiserConfigs {
		if info, err := os.Stat(filepath.Join(repoRoot, c)); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func findDepCruiseBinary(repoRoot string) string {
	if bin := common.FindBinary("depcruise"); bin != "" {
		return bin
	}
	local := filepath.Join(repoRoot, "node_modules", ".bin", "depcruise")
	if info, err := os.Stat(local); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
		return local
	}
	return ""
}
