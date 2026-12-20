package golang

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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
	_, err := os.Stat(filepath.Join(repoRoot, "go.mod"))
	return err == nil
}

func (a *Adapter) TestCommand() []string {
	return []string{"go", "test", "-count=1", "./..."}
}

func (a *Adapter) PreWrite(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	if !a.cfg.Enabled || strings.ToLower(filepath.Ext(vf.Path)) != ".go" {
		return domain.AllowDecision(AdapterName)
	}

	var results []domain.Decision
	if a.cfg.GoFmt {
		results = append(results, a.runGoFmt(ctx, vf, mode))
	}
	if a.cfg.AstGrep {
		results = append(results, a.runAstGrep(ctx, vf, mode))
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
	cmd := exec.CommandContext(ctx, goBin, "vet", "./...")
	cmd.Dir = repoRoot
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if msg == "" {
			msg = err.Error()
		}
		return domain.DenyDecision(ruleGoVet, fmt.Sprintf("go vet failed: %s", msg))
	}
	return domain.AllowDecision(ruleGoVet)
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
	if stdout.String() != vf.Content {
		reason := fmt.Sprintf("file %s is not gofmt-formatted", filepath.Base(vf.Path))
		if mode == domain.ModeCheck {
			return domain.DenyDecision(ruleGoFmt, reason)
		}
		return domain.WarnDecision(ruleGoFmt, reason)
	}
	return domain.AllowDecision(ruleGoFmt)
}

func (a *Adapter) runAstGrep(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision {
	bin := findBinary("ast-grep")
	if bin == "" {
		return a.missingTool("ast-grep", mode)
	}
	tmp, err := os.CreateTemp("", "orchestrar-*.go")
	if err != nil {
		return domain.WarnDecision(ruleAstGrep, fmt.Sprintf("create temp file: %v", err))
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(vf.Content); err != nil {
		_ = tmp.Close()
		return domain.WarnDecision(ruleAstGrep, fmt.Sprintf("write temp file: %v", err))
	}
	_ = tmp.Close()

	cmd := exec.CommandContext(ctx, bin, "scan", tmp.Name())
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if msg == "" {
			msg = err.Error()
		}
		if mode == domain.ModeCheck {
			return domain.DenyDecision(ruleAstGrep, msg)
		}
		return domain.WarnDecision(ruleAstGrep, msg)
	}
	return domain.AllowDecision(ruleAstGrep)
}

func (a *Adapter) missingTool(tool string, mode domain.ExecutionMode) domain.Decision {
	if mode == domain.ModeCheck && a.isRequired(tool) {
		d := domain.DenyDecision(AdapterName, fmt.Sprintf("required tool %q not found in PATH", tool))
		d.ToolMissing = tool
		return d
	}
	return domain.Decision{
		Kind:        domain.DecisionAllow,
		Rule:        AdapterName,
		ToolMissing: tool,
	}
}

func (a *Adapter) isRequired(tool string) bool {
	for _, r := range a.cfg.RequiredTools {
		if r == tool {
			return true
		}
	}
	return false
}

func findBinary(name string) string {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		normDir := filepath.ToSlash(dir)
		if strings.Contains(normDir, ".gemini/antigravity-cli/bin") {
			continue
		}
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, ".local", "go", "bin", name)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
	}
	return ""
}
