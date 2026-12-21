package harnesses

import (
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
)

func relSlash(cwd, targetPath string) string {
	if targetPath == "" {
		return ""
	}
	rel := targetPath
	if filepath.IsAbs(targetPath) && cwd != "" {
		if r, err := filepath.Rel(cwd, targetPath); err == nil {
			rel = r
		}
	}
	rel = filepath.ToSlash(filepath.Clean(rel))
	rel = strings.TrimPrefix(rel, "./")
	return rel
}

func isTestFilePath(relPath string) bool {
	norm := strings.ToLower(filepath.ToSlash(relPath))
	base := filepath.Base(norm)
	if strings.HasSuffix(base, "_test.go") ||
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") ||
		strings.HasSuffix(base, "_test.py") ||
		strings.HasSuffix(base, "_spec.rb") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") {
		return true
	}
	for _, seg := range strings.Split(norm, "/") {
		switch seg {
		case "test", "tests", "__tests__", "spec":
			return true
		}
	}
	return false
}

func isInProdPaths(relPath string, prodPaths []string) bool {
	if len(prodPaths) == 0 {
		return true
	}
	norm := strings.TrimPrefix(filepath.ToSlash(relPath), "./")
	for _, p := range prodPaths {
		prefix := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(p)), "./")
		if prefix == "" {
			continue
		}
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		if strings.HasPrefix(norm, prefix) || norm == strings.TrimSuffix(prefix, "/") {
			return true
		}
	}
	return false
}

func repoHasTests(repoRoot string, ignorePaths []string) bool {
	if repoRoot == "" {
		return false
	}
	root := config.ResolveRepoRoot(repoRoot)
	found := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || isIgnoredPath(rel, ignorePaths)) {
				return filepath.SkipDir
			}
			return nil
		}
		if isIgnoredPath(rel, ignorePaths) {
			return nil
		}
		if isTestFilePath(rel) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}
