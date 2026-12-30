package common

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// FindBinary locates a tool binary in PATH (skipping broken rtk shims).
func FindBinary(name string) string {
	return config.FindToolBinary(name)
}

// MissingToolDecision returns Deny in ModeCheck when tool is required, otherwise Allow with ToolMissing.
func MissingToolDecision(adapterName, tool string, mode domain.ExecutionMode, required []string) domain.Decision {
	if mode == domain.ModeCheck && isRequired(tool, required) {
		d := domain.DenyDecision(adapterName, fmt.Sprintf("required tool %q not found in PATH", tool))
		d.ToolMissing = tool
		return d
	}
	return domain.Decision{
		Kind:        domain.DecisionAllow,
		Rule:        adapterName,
		ToolMissing: tool,
	}
}

func isRequired(tool string, required []string) bool {
	for _, r := range required {
		if r == tool {
			return true
		}
	}
	return false
}

// HasAnyFile reports whether at least one candidate filename exists inside dir.
func HasAnyFile(dir string, names ...string) bool {
	for _, n := range names {
		if info, err := os.Stat(filepath.Join(dir, n)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// HasExtension reports whether path matches any listed extension (case-insensitive).
func HasExtension(path string, exts ...string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	for _, want := range exts {
		if ext == strings.ToLower(want) {
			return true
		}
	}
	return false
}

// WarnOrDeny returns DenyDecision in ModeCheck and WarnDecision in ModeHook.
func WarnOrDeny(rule, msg string, mode domain.ExecutionMode) domain.Decision {
	if mode == domain.ModeCheck {
		return domain.DenyDecision(rule, msg)
	}
	return domain.WarnDecision(rule, msg)
}

// RunStdinTool runs bin with args, feeding stdinContent and returning combined output.
func RunStdinTool(ctx context.Context, bin string, args []string, stdinContent string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(stdinContent)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// RunDirTool runs bin with args inside dir and returns combined output.
func RunDirTool(ctx context.Context, bin string, args []string, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// RunTempFileTool writes virtual file content to a temporary file preserving extension and executes bin.
func RunTempFileTool(ctx context.Context, bin string, argsPrefix []string, vf domain.VirtualFile) (string, error) {
	return RunTempFileToolInDir(ctx, bin, argsPrefix, "", vf)
}

// RunTempFileToolInDir writes virtual file content to a temporary file preserving extension
// and executes bin inside workDir (when non-empty).
func RunTempFileToolInDir(ctx context.Context, bin string, argsPrefix []string, workDir string, vf domain.VirtualFile) (string, error) {
	ext := filepath.Ext(vf.Path)
	tmp, err := os.CreateTemp("", "orchestrar-*"+ext)
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	if _, wErr := tmp.WriteString(vf.Content); wErr != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write temp file: %w", wErr)
	}
	if cErr := tmp.Close(); cErr != nil {
		return "", fmt.Errorf("close temp file: %w", cErr)
	}

	args := append(append([]string{}, argsPrefix...), tmp.Name())
	cmd := exec.CommandContext(ctx, bin, args...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()
	return strings.TrimSpace(out.String()), runErr
}

// RunAstGrepVirtual executes `ast-grep scan` on virtual file content when ast-grep is available.
func RunAstGrepVirtual(ctx context.Context, adapterName, rule string, vf domain.VirtualFile, mode domain.ExecutionMode, required []string) domain.Decision {
	bin := FindBinary("ast-grep")
	if bin == "" {
		return MissingToolDecision(adapterName, "ast-grep", mode, required)
	}
	args, workDir := resolveAstGrepArgs(vf.Path)
	out, err := RunTempFileToolInDir(ctx, bin, args, workDir, vf)
	if err != nil {
		msg := out
		if msg == "" {
			msg = err.Error()
		}
		return WarnOrDeny(rule, msg, mode)
	}
	return domain.AllowDecision(rule)
}

func resolveAstGrepArgs(filePath string) ([]string, string) {
	abs := filePath
	if abs != "" && !filepath.IsAbs(abs) {
		if a, err := filepath.Abs(abs); err == nil {
			abs = a
		}
	}
	if abs != "" {
		if cfg, dir := findAstGrepConfig(filepath.Dir(abs)); cfg != "" {
			return []string{"scan", "--config", cfg}, dir
		}
	}
	if filePath == "" || !filepath.IsAbs(filePath) {
		if cwd, err := os.Getwd(); err == nil {
			if cfg, dir := findAstGrepConfig(cwd); cfg != "" {
				return []string{"scan", "--config", cfg}, dir
			}
		}
	}
	return []string{"scan"}, ""
}

func findAstGrepConfig(startDir string) (string, string) {
	candidates := []string{"sgconfig.yml", "sgconfig.yaml", filepath.Join(".orchestrar", "sgconfig.yml")}
	dir := startDir
	for {
		for _, c := range candidates {
			p := filepath.Join(dir, c)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p, dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
}
