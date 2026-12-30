package installer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
)

func TestUninstallAntigravityKeepsBinaryForRemainingHosts(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, ".local", "bin")
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "orchestrar")
	seedUserConfigs(t, home)

	_, err := InstallHosts(MultiOptions{
		Hosts:        []hostdetect.HostID{hostdetect.HostAntigravity, hostdetect.HostClaude},
		PluginDir:    pluginDir,
		BinDir:       binDir,
		HomeDir:      home,
		SourceBinary: testSourceBinary(t),
		Version:      "2.0.0",
		Bundle:       testBundle(),
	})
	if err != nil {
		t.Fatalf("InstallHosts: %v", err)
	}

	if _, err := UninstallHosts([]hostdetect.HostID{hostdetect.HostAntigravity}, pluginDir, binDir, home); err != nil {
		t.Fatalf("UninstallHosts antigravity: %v", err)
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Fatalf("antigravity pluginDir should be removed")
	}
	binPath := filepath.Join(binDir, BinaryName())
	fi, err := os.Lstat(binPath)
	if err != nil {
		t.Fatalf("expected binary materialized at %s, got err=%v", binPath, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("expected regular file after materializing binary, got symlink")
	}
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("binary must remain usable for Claude: %v", err)
	}

	// Now remove Claude -> no hosts remain -> binary should be removed.
	if _, err := UninstallHosts([]hostdetect.HostID{hostdetect.HostClaude}, pluginDir, binDir, home); err != nil {
		t.Fatalf("UninstallHosts claude: %v", err)
	}
	if _, err := os.Lstat(binPath); !os.IsNotExist(err) {
		t.Fatalf("expected binary removed when no hosts remain, got err=%v", err)
	}
}

func TestUninstallLastHostRemovesBinary(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(home, ".local", "bin")
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "orchestrar")
	seedUserConfigs(t, home)

	if _, err := InstallHosts(MultiOptions{
		Hosts:        []hostdetect.HostID{hostdetect.HostCodex},
		PluginDir:    pluginDir,
		BinDir:       binDir,
		HomeDir:      home,
		SourceBinary: testSourceBinary(t),
		Version:      "2.0.0",
		Bundle:       testBundle(),
	}); err != nil {
		t.Fatalf("InstallHosts codex: %v", err)
	}
	binPath := filepath.Join(binDir, BinaryName())
	if _, err := UninstallHosts([]hostdetect.HostID{hostdetect.HostCodex}, pluginDir, binDir, home); err != nil {
		t.Fatalf("UninstallHosts codex: %v", err)
	}
	if _, err := os.Lstat(binPath); !os.IsNotExist(err) {
		t.Fatalf("expected binary removed after uninstalling last host, got err=%v", err)
	}
}

func TestInstallHostsDerivesDefaultsFromHomeDir(t *testing.T) {
	home := t.TempDir()
	seedUserConfigs(t, home)
	res, err := InstallHosts(MultiOptions{
		Hosts:        []hostdetect.HostID{hostdetect.HostClaude},
		HomeDir:      home,
		SourceBinary: testSourceBinary(t),
		Version:      "2.0.0",
		Bundle:       testBundle(),
	})
	if err != nil {
		t.Fatalf("InstallHosts: %v", err)
	}
	if filepath.Dir(filepath.Dir(res.BinDir)) != home {
		t.Fatalf("expected binDir derived from homeDir %s, got %s", home, res.BinDir)
	}
}
