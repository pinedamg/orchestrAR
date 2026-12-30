package stopgate

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// CheckLevel describes how thorough the adaptive Stop verification should be.
type CheckLevel string

const (
	LevelNone   CheckLevel = "none"
	LevelLight  CheckLevel = "light"
	LevelMedium CheckLevel = "medium"

	defaultMediumThreshold = 3
)

var defaultContractMarkers = []string{
	"/domain/",
	"/ports/",
	"orchestrar.toml",
	"go.mod",
	"go.sum",
	"pyproject.toml",
	"package.json",
	"gemfile",
	"composer.json",
}

// ClassifyChanges deterministically selects LevelNone, LevelLight, or LevelMedium
// based on changed file count, import/require diffs, and contract paths.
func ClassifyChanges(cfg domain.StopConfig, changedFiles []string, diffText string) CheckLevel {
	if len(changedFiles) == 0 {
		return LevelNone
	}
	threshold := cfg.MediumThreshold
	if threshold <= 0 {
		threshold = defaultMediumThreshold
	}
	if len(changedFiles) > threshold {
		return LevelMedium
	}
	if hasImportDiff(diffText) {
		return LevelMedium
	}
	for _, f := range changedFiles {
		if touchesContractPath(f, cfg.ContractPaths) {
			return LevelMedium
		}
	}
	return LevelLight
}

func hasImportDiff(diffText string) bool {
	if diffText == "" {
		return false
	}
	for _, raw := range strings.Split(diffText, "\n") {
		if strings.HasPrefix(raw, "+++") || strings.HasPrefix(raw, "---") {
			continue
		}
		if !strings.HasPrefix(raw, "+") && !strings.HasPrefix(raw, "-") {
			continue
		}
		line := strings.TrimSpace(raw[1:])
		if strings.HasPrefix(line, "import ") ||
			strings.HasPrefix(line, "import(") ||
			strings.HasPrefix(line, "from ") ||
			strings.HasPrefix(line, "require(") ||
			strings.HasPrefix(line, "require ") ||
			strings.HasPrefix(line, "require_relative ") ||
			isGoImportSpecLine(line) {
			return true
		}
	}
	return false
}

func isGoImportSpecLine(line string) bool {
	if strings.ContainsAny(line, "()") {
		return false
	}
	if strings.HasPrefix(line, `"`) && strings.HasSuffix(line, `"`) && strings.Count(line, `"`) == 2 {
		return len(line) > 2
	}
	fields := strings.Fields(line)
	if len(fields) == 2 {
		path := fields[1]
		return strings.HasPrefix(path, `"`) && strings.HasSuffix(path, `"`) && strings.Count(path, `"`) == 2 && len(path) > 2
	}
	return false
}

func touchesContractPath(relPath string, contractPaths []string) bool {
	norm := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(relPath), "./"))
	base := filepath.Base(norm)
	patterns := contractPaths
	if len(patterns) == 0 {
		for _, m := range defaultContractMarkers {
			if strings.Contains(norm, m) || base == m {
				return true
			}
		}
		return false
	}
	for _, pat := range patterns {
		p := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(pat)), "./"))
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "**/") && strings.HasSuffix(p, "/**") {
			inner := strings.TrimSuffix(strings.TrimPrefix(p, "**/"), "/**")
			if inner != "" && (strings.HasPrefix(norm, inner+"/") || strings.Contains(norm, "/"+inner+"/")) {
				return true
			}
			continue
		}
		if norm == p || base == p {
			return true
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

// CollectGitChanges reads modified/untracked files and unstaged+staged diffs from git.
func CollectGitChanges(repoRoot string) ([]string, string) {
	statusCmd := exec.Command("git", "status", "--porcelain")
	statusCmd.Dir = repoRoot
	out, err := statusCmd.Output()
	if err != nil {
		return nil, ""
	}
	var files []string
	for _, line := range strings.Split(strings.TrimRight(string(out), "\r\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = strings.TrimSpace(path[idx+4:])
		}
		if path != "" {
			files = append(files, filepath.ToSlash(path))
		}
	}
	diffCmd := exec.Command("git", "diff", "HEAD", "--unified=0")
	diffCmd.Dir = repoRoot
	diffOut, _ := diffCmd.Output()
	return files, string(diffOut)
}
