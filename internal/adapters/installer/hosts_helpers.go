package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
)

func resolveHostDefaults(homeDir, binDir, pluginDir string) (string, string, string, error) {
	explicitHome := homeDir != ""
	if !explicitHome {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", "", "", fmt.Errorf("resolve home dir: %w", err)
		}
		homeDir = h
	}
	if binDir == "" {
		if explicitHome {
			if runtime.GOOS == "windows" {
				binDir = filepath.Join(homeDir, "AppData", "Local", "orchestrar")
			} else {
				binDir = filepath.Join(homeDir, ".local", "bin")
			}
		} else {
			binDir = DefaultBinDir()
		}
	}
	if pluginDir == "" {
		if explicitHome {
			pluginDir = filepath.Join(homeDir, ".gemini", "config", "plugins", "orchestrar")
		} else {
			pluginDir = config.ResolveInstalledPluginDir()
		}
	}
	return homeDir, binDir, pluginDir, nil
}

func isClaudeInstalled(homeDir string) bool {
	if _, err := os.Stat(filepath.Join(homeDir, ".claude", "plugins", "orchestrar")); err == nil {
		return true
	}
	return fileHasOrchestrARHook(filepath.Join(homeDir, ".claude", "settings.json"))
}

func isCodexInstalled(homeDir string) bool {
	if _, err := os.Stat(filepath.Join(homeDir, ".codex", "plugins", "orchestrar")); err == nil {
		return true
	}
	return fileHasOrchestrARHook(filepath.Join(homeDir, ".codex", "hooks.json"))
}

func fileHasOrchestrARHook(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return isOrchestrARHookCommand(strings.ToLower(string(data)))
}

func materializeBinary(pluginDir, binDir string) error {
	src := filepath.Join(pluginDir, "bin", BinaryName())
	dst := filepath.Join(binDir, BinaryName())
	if _, err := os.Stat(src); err != nil {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	return WriteFileAtomic(dst, data, 0o755)
}
