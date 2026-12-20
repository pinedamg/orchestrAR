package rules

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	ruleFilePrefix = "orchestrar-"
	ruleFileSuffix = ".md"
	rulesSubdir    = ".agents/rules"
)

//go:embed snippets/*.md
var snippetsFS embed.FS

// Compiler embeds starter semantic rule snippets and compiles enabled ones into .agents/rules/.
type Compiler struct{}

// NewCompiler returns a Compiler backed by embedded Markdown snippets.
func NewCompiler() *Compiler {
	return &Compiler{}
}

// Available returns the sorted names of all embedded rule snippets.
func (c *Compiler) Available() []string {
	entries, err := snippetsFS.ReadDir("snippets")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ruleFileSuffix) {
			names = append(names, strings.TrimSuffix(e.Name(), ruleFileSuffix))
		}
	}
	sort.Strings(names)
	return names
}

// Sync writes enabled embedded rules into .agents/rules/orchestrar-*.md and removes
// previously generated orchestrar-*.md files that are no longer enabled.
func (c *Compiler) Sync(repoRoot string, enabled []string) ([]string, error) {
	targetDir := filepath.Join(repoRoot, filepath.FromSlash(rulesSubdir))
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, fmt.Errorf("create rules dir: %w", err)
	}

	wanted := make(map[string]bool, len(enabled))
	var written []string
	for _, name := range enabled {
		clean := strings.TrimSpace(name)
		if clean == "" {
			continue
		}
		data, err := snippetsFS.ReadFile("snippets/" + clean + ruleFileSuffix)
		if err != nil {
			return nil, fmt.Errorf("unknown rule %q (available: %s)", clean, strings.Join(c.Available(), ", "))
		}
		outName := ruleFilePrefix + clean + ruleFileSuffix
		outPath := filepath.Join(targetDir, outName)
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			return nil, fmt.Errorf("write %s: %w", outPath, err)
		}
		wanted[outName] = true
		written = append(written, outPath)
	}

	existing, err := os.ReadDir(targetDir)
	if err == nil {
		for _, e := range existing {
			if e.IsDir() {
				continue
			}
			n := e.Name()
			if strings.HasPrefix(n, ruleFilePrefix) && strings.HasSuffix(n, ruleFileSuffix) && !wanted[n] {
				_ = os.Remove(filepath.Join(targetDir, n))
			}
		}
	}
	return written, nil
}
