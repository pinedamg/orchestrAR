package installer

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pinedamg/orchestrAR/internal/adapters/agentplugins"
	"github.com/pinedamg/orchestrAR/internal/adapters/claudecode"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const codexTrustNote = "Codex CLI note: repo-level hooks (.codex/hooks.json) only load after marking the project as trusted; user hooks in ~/.codex/hooks.json may require approving via /hooks (workaround for openai/codex#47925)."

// MultiOptions configures a multi-host orchestrAR installation.
type MultiOptions struct {
	Hosts             []hostdetect.HostID
	PluginDir         string
	BinDir            string
	HomeDir           string
	SourceBinary      string
	Version           string
	ForceConfig       bool
	Config            *domain.Config
	WriteGlobalConfig bool
	Bundle            fs.FS
}

// HostResult summarizes the install or uninstall outcome for a single host.
type HostResult struct {
	Host       hostdetect.HostID
	TargetPath string
	PluginDir  string
	BackupPath string
	Note       string
}

// MultiResult summarizes a multi-host installation.
type MultiResult struct {
	BinPath    string
	LinkPath   string
	BinDir     string
	Version    string
	ConfigPath string
	Results    []HostResult
}

// InstallHosts installs orchestrAR across the requested hosts without modifying
// ~/.gemini when Antigravity is not selected.
func InstallHosts(opts MultiOptions) (MultiResult, error) {
	if len(opts.Hosts) == 0 {
		return MultiResult{}, fmt.Errorf("at least one host must be selected")
	}

	homeDir, binDir, pluginDir, err := resolveHostDefaults(opts.HomeDir, opts.BinDir, opts.PluginDir)
	if err != nil {
		return MultiResult{}, err
	}
	srcBin := opts.SourceBinary
	if srcBin == "" {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			return MultiResult{}, fmt.Errorf("resolve executable: %w", exeErr)
		}
		srcBin = exe
	}
	ver := opts.Version
	if ver == "" {
		ver = "v2.0.0-dev"
	}

	multiRes := MultiResult{
		BinDir:  binDir,
		Version: ver,
		Results: make([]HostResult, 0, len(opts.Hosts)),
	}

	if hasHost(opts.Hosts, hostdetect.HostAntigravity) {
		res, installErr := Install(Options{
			PluginDir:    pluginDir,
			BinDir:       binDir,
			SourceBinary: srcBin,
			Version:      ver,
			ForceConfig:  opts.ForceConfig,
			Bundle:       opts.Bundle,
		})
		if installErr != nil {
			return MultiResult{}, installErr
		}
		multiRes.BinPath = res.BinPath
		multiRes.LinkPath = res.LinkPath
		multiRes.Results = append(multiRes.Results, HostResult{
			Host:       hostdetect.HostAntigravity,
			TargetPath: res.PluginDir,
			PluginDir:  res.PluginDir,
		})
	} else {
		targetBin := filepath.Join(binDir, BinaryName())
		if binErr := installBinaryAtomic(srcBin, targetBin); binErr != nil {
			return MultiResult{}, binErr
		}
		multiRes.BinPath = targetBin
		multiRes.LinkPath = targetBin
	}

	hookBin := multiRes.LinkPath

	if hasHost(opts.Hosts, hostdetect.HostClaude) {
		hr, claudeErr := installClaudeHost(homeDir, hookBin, ver)
		if claudeErr != nil {
			return multiRes, claudeErr
		}
		multiRes.Results = append(multiRes.Results, hr)
	}

	if hasHost(opts.Hosts, hostdetect.HostCodex) {
		hr, codexErr := installCodexHost(homeDir, hookBin, ver)
		if codexErr != nil {
			return multiRes, codexErr
		}
		multiRes.Results = append(multiRes.Results, hr)
	}

	if opts.Config != nil {
		rawTOML, marshalErr := MarshalConfigTOML(*opts.Config)
		if marshalErr != nil {
			return multiRes, marshalErr
		}
		if opts.WriteGlobalConfig {
			cfgPath := filepath.Join(homeDir, ".config", config.PluginName, config.ConfigFileName)
			if opts.HomeDir == "" {
				cfgPath = config.ResolveGlobalConfigPath()
			}
			if writeErr := writeFileAtomic(cfgPath, rawTOML, 0o644); writeErr != nil {
				return multiRes, writeErr
			}
			multiRes.ConfigPath = cfgPath
		}
	}

	return multiRes, nil
}

// UninstallHosts removes orchestrAR artifacts and managed hooks for each host.
func UninstallHosts(hosts []hostdetect.HostID, pluginDir, binDir, homeDir string) ([]HostResult, error) {
	resolvedHome, resolvedBin, resolvedPlugin, err := resolveHostDefaults(homeDir, binDir, pluginDir)
	if err != nil {
		return nil, err
	}

	removingAG := hasHost(hosts, hostdetect.HostAntigravity)
	results := make([]HostResult, 0, len(hosts))
	for _, host := range hosts {
		switch host {
		case hostdetect.HostAntigravity:
			keepBin := (!hasHost(hosts, hostdetect.HostClaude) && isClaudeInstalled(resolvedHome)) ||
				(!hasHost(hosts, hostdetect.HostCodex) && isCodexInstalled(resolvedHome))
			if keepBin {
				if err := materializeBinary(resolvedPlugin, resolvedBin); err != nil {
					return results, err
				}
				if rmErr := os.RemoveAll(resolvedPlugin); rmErr != nil {
					return results, fmt.Errorf("remove %s: %w", resolvedPlugin, rmErr)
				}
			} else if rmErr := Uninstall(resolvedPlugin, resolvedBin); rmErr != nil {
				return results, rmErr
			}
			results = append(results, HostResult{
				Host:       hostdetect.HostAntigravity,
				TargetPath: resolvedPlugin,
				PluginDir:  resolvedPlugin,
			})
		case hostdetect.HostClaude:
			settingsPath := filepath.Join(resolvedHome, ".claude", "settings.json")
			claudePluginDir := filepath.Join(resolvedHome, ".claude", "plugins", "orchestrar")
			_, bak, rmErr := RemoveManagedHooks(settingsPath)
			if rmErr != nil {
				return results, rmErr
			}
			if rmErr := os.RemoveAll(claudePluginDir); rmErr != nil {
				return results, fmt.Errorf("remove %s: %w", claudePluginDir, rmErr)
			}
			results = append(results, HostResult{
				Host:       hostdetect.HostClaude,
				TargetPath: settingsPath,
				PluginDir:  claudePluginDir,
				BackupPath: bak,
			})
		case hostdetect.HostCodex:
			codexHooksPath := filepath.Join(resolvedHome, ".codex", "hooks.json")
			codexPluginDir := filepath.Join(resolvedHome, ".codex", "plugins", "orchestrar")
			_, bak, rmErr := RemoveManagedHooks(codexHooksPath)
			if rmErr != nil {
				return results, rmErr
			}
			if rmErr := os.RemoveAll(codexPluginDir); rmErr != nil {
				return results, fmt.Errorf("remove %s: %w", codexPluginDir, rmErr)
			}
			results = append(results, HostResult{
				Host:       hostdetect.HostCodex,
				TargetPath: codexHooksPath,
				PluginDir:  codexPluginDir,
				BackupPath: bak,
			})
		default:
			return results, fmt.Errorf("unsupported host %q", host)
		}
	}
	if !removingAG {
		_, agErr := os.Stat(resolvedPlugin)
		if os.IsNotExist(agErr) && !isClaudeInstalled(resolvedHome) && !isCodexInstalled(resolvedHome) {
			binPath := filepath.Join(resolvedBin, BinaryName())
			if rmErr := os.Remove(binPath); rmErr != nil && !os.IsNotExist(rmErr) {
				return results, fmt.Errorf("remove %s: %w", binPath, rmErr)
			}
		}
	}
	return results, nil
}

func installClaudeHost(homeDir, hookBin, version string) (HostResult, error) {
	claudePluginDir := filepath.Join(homeDir, ".claude", "plugins", "orchestrar")
	manifestPath := filepath.Join(claudePluginDir, ".claude-plugin", "plugin.json")
	if err := writeJSONStructAtomic(manifestPath, claudecode.BuildPluginManifest(version)); err != nil {
		return HostResult{}, err
	}

	settingsPath := filepath.Join(homeDir, ".claude", "settings.json")
	bak, err := MergeManagedHooks(settingsPath, claudecode.BuildSettingsHooks(hookBin), nil)
	if err != nil {
		return HostResult{}, err
	}
	return HostResult{
		Host:       hostdetect.HostClaude,
		TargetPath: settingsPath,
		PluginDir:  claudePluginDir,
		BackupPath: bak,
	}, nil
}

func installCodexHost(homeDir, hookBin, version string) (HostResult, error) {
	codexPluginDir := filepath.Join(homeDir, ".codex", "plugins", "orchestrar")
	if err := writeJSONStructAtomic(filepath.Join(codexPluginDir, "plugin.json"), agentplugins.BuildPluginManifest(version)); err != nil {
		return HostResult{}, err
	}
	if err := writeJSONStructAtomic(filepath.Join(codexPluginDir, "hooks.json"), agentplugins.BuildHooksManifest(hookBin)); err != nil {
		return HostResult{}, err
	}

	codexHooksPath := filepath.Join(homeDir, ".codex", "hooks.json")
	defaults := map[string]any{"$schema": agentplugins.HooksSchemaURL}
	bak, err := MergeManagedHooks(codexHooksPath, agentplugins.BuildCodexHooks(hookBin), defaults)
	if err != nil {
		return HostResult{}, err
	}
	return HostResult{
		Host:       hostdetect.HostCodex,
		TargetPath: codexHooksPath,
		PluginDir:  codexPluginDir,
		BackupPath: bak,
		Note:       codexTrustNote,
	}, nil
}

func writeJSONStructAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	return writeFileAtomic(path, append(data, '\n'), 0o644)
}

func hasHost(hosts []hostdetect.HostID, target hostdetect.HostID) bool {
	for _, h := range hosts {
		if h == target {
			return true
		}
	}
	return false
}
