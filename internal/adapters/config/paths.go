package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const PluginName = "orchestrar"

// ResolvePluginDataDir resolves the persistent writable data directory for orchestrAR.
// Precedence: explicit override -> PLUGIN_DATA env -> Antigravity CLI/App/IDE plugin_data -> UserCacheDir -> TempDir.
func ResolvePluginDataDir(override string) string {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return trimmed
	}
	if envDir := strings.TrimSpace(os.Getenv("PLUGIN_DATA")); envDir != "" {
		return envDir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, surface := range []string{"antigravity-cli", "antigravity", "antigravity-ide"} {
			surfaceDir := filepath.Join(home, ".gemini", surface)
			if info, statErr := os.Stat(surfaceDir); statErr == nil && info.IsDir() {
				return filepath.Join(surfaceDir, "plugin_data", PluginName)
			}
		}
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, PluginName)
	}
	return filepath.Join(os.TempDir(), PluginName)
}

// ResolveInstalledPluginDir returns Antigravity's standard plugin install location.
func ResolveInstalledPluginDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".gemini", "config", "plugins", PluginName)
	}
	return ""
}

// ResolveRepoRoot walks up from startDir until .git is found, falling back to Abs(startDir).
func ResolveRepoRoot(startDir string) string {
	if startDir == "" {
		if wd, err := os.Getwd(); err == nil {
			startDir = wd
		}
	}
	abs, err := filepath.Abs(startDir)
	if err != nil {
		return startDir
	}
	curr := abs
	for {
		if _, gitErr := os.Stat(filepath.Join(curr, ".git")); gitErr == nil {
			return curr
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return abs
		}
		curr = parent
	}
}

// FindToolBinary locates an executable in PATH, skipping broken Antigravity rtk wrappers,
// and falls back to $HOME/.local/go/bin/<name>.
func FindToolBinary(name string) string {
	candidates := []string{name}
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		candidates = append(candidates, name+".exe")
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		normDir := filepath.ToSlash(dir)
		if strings.Contains(normDir, ".gemini/antigravity-cli/bin") {
			continue
		}
		for _, candName := range candidates {
			candidate := filepath.Join(dir, candName)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0) {
				return candidate
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, candName := range candidates {
			candidate := filepath.Join(home, ".local", "go", "bin", candName)
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0) {
				return candidate
			}
		}
	}
	return ""
}
