package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	orchestrar "github.com/pinedamg/orchestrAR"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/installer"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func cmdInstall(args []string, dataDir string, stdout, stderr io.Writer) int {
	var pluginDir, binDir, hostFlag, presetFlag, harnessesFlag string
	var forceConfig bool
	hasHost := false

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--plugin-dir":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(stderr, "flag --plugin-dir requires a value")
				return 1
			}
			pluginDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--plugin-dir="):
			pluginDir = strings.TrimPrefix(a, "--plugin-dir=")
		case a == "--bin-dir":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(stderr, "flag --bin-dir requires a value")
				return 1
			}
			binDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--bin-dir="):
			binDir = strings.TrimPrefix(a, "--bin-dir=")
		case a == "--host":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(stderr, "flag --host requires a value")
				return 1
			}
			hostFlag = args[i+1]
			hasHost = true
			i++
		case strings.HasPrefix(a, "--host="):
			hostFlag = strings.TrimPrefix(a, "--host=")
			hasHost = true
		case a == "--preset":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(stderr, "flag --preset requires a value")
				return 1
			}
			presetFlag = args[i+1]
			i++
		case strings.HasPrefix(a, "--preset="):
			presetFlag = strings.TrimPrefix(a, "--preset=")
		case a == "--harnesses":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(stderr, "flag --harnesses requires a value")
				return 1
			}
			harnessesFlag = args[i+1]
			i++
		case strings.HasPrefix(a, "--harnesses="):
			harnessesFlag = strings.TrimPrefix(a, "--harnesses=")
		case a == "--force-config":
			forceConfig = true
		default:
			_, _ = fmt.Fprintf(stderr, "unknown install flag %q\n", a)
			return 1
		}
	}

	var installCfg *domain.Config
	writeGlobal := false
	var hosts []hostdetect.HostID
	var cancelled bool
	var err error
	globalCfgPath := config.ResolveGlobalConfigPath()

	if !hasHost && pluginDir == "" && presetFlag == "" && harnessesFlag == "" && isTTY() {
		detected := hostdetect.Detect(hostdetect.DefaultEnv())
		initialCfg := config.DefaultConfig()
		if loaded, _, loadErr := config.LoadFile(globalCfgPath); loadErr == nil {
			initialCfg = loaded
		} else if !errors.Is(loadErr, os.ErrNotExist) {
			_, _ = fmt.Fprintf(stderr, "install failed: existing config %s is invalid: %v\n", globalCfgPath, loadErr)
			return 1
		}
		var chosen domain.Config
		hosts, chosen, cancelled, err = installer.RunInstallWizard(detected, initialCfg, Version)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "install failed: %v\n", err)
			return 1
		}
		if cancelled {
			_, _ = fmt.Fprintln(stdout, "Install cancelled.")
			return 0
		}
		installCfg = &chosen
		writeGlobal = true
	} else {
		hosts, cancelled, err = resolveInstallHosts(hasHost, hostFlag, pluginDir)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "install failed: %v\n", err)
			return 1
		}
		if cancelled {
			_, _ = fmt.Fprintln(stdout, "Install cancelled.")
			return 0
		}
		if presetFlag != "" || harnessesFlag != "" {
			baseCfg := config.DefaultConfig()
			if loaded, _, loadErr := config.LoadFile(globalCfgPath); loadErr == nil {
				baseCfg = loaded
			} else if !errors.Is(loadErr, os.ErrNotExist) {
				_, _ = fmt.Fprintf(stderr, "install failed: existing config %s is invalid: %v\n", globalCfgPath, loadErr)
				return 1
			}
			cfg, cfgErr := applyConfigFlags(baseCfg, presetFlag, harnessesFlag)
			if cfgErr != nil {
				_, _ = fmt.Fprintf(stderr, "install failed: %v\n", cfgErr)
				return 1
			}
			installCfg = &cfg
			writeGlobal = true
		}
	}

	res, err := installer.InstallHosts(installer.MultiOptions{
		Hosts:             hosts,
		PluginDir:         pluginDir,
		BinDir:            binDir,
		Version:           Version,
		ForceConfig:       forceConfig,
		Config:            installCfg,
		WriteGlobalConfig: writeGlobal,
		Bundle:            orchestrar.PluginBundle,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "install failed: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(stdout, "Installed orchestrAR %s\n", res.Version)
	var agPluginDir string
	for _, hr := range res.Results {
		_, _ = fmt.Fprintf(stdout, "  host:        %s\n", hr.Host)
		_, _ = fmt.Fprintf(stdout, "  target_path: %s\n", hr.TargetPath)
		if hr.BackupPath != "" {
			_, _ = fmt.Fprintf(stdout, "  backup:      %s\n", hr.BackupPath)
		}
		if hr.Note != "" {
			_, _ = fmt.Fprintf(stdout, "  note:        %s\n", hr.Note)
		}
		if hr.Host == hostdetect.HostAntigravity {
			agPluginDir = hr.PluginDir
		}
	}
	if res.ConfigPath != "" {
		_, _ = fmt.Fprintf(stdout, "  config_path: %s\n", res.ConfigPath)
	}
	_, _ = fmt.Fprintf(stdout, "  bin_path:    %s\n", res.BinPath)
	_, _ = fmt.Fprintf(stdout, "  cli_link:    %s\n", res.LinkPath)
	if !dirInPATH(res.BinDir) {
		_, _ = fmt.Fprintf(stderr, "WARNING: %s is not in PATH. Add it to your shell profile.\n", res.BinDir)
	}
	if agPluginDir != "" {
		inspect.Health(agPluginDir, dataDir, stdout, stderr)
	}
	return 0
}

func cmdUninstall(args []string, stdout, stderr io.Writer) int {
	var pluginDir, binDir, hostFlag string
	hasHost := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--plugin-dir" && i+1 < len(args):
			pluginDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--plugin-dir="):
			pluginDir = strings.TrimPrefix(a, "--plugin-dir=")
		case a == "--bin-dir" && i+1 < len(args):
			binDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--bin-dir="):
			binDir = strings.TrimPrefix(a, "--bin-dir=")
		case a == "--host" && i+1 < len(args):
			hostFlag = args[i+1]
			hasHost = true
			i++
		case strings.HasPrefix(a, "--host="):
			hostFlag = strings.TrimPrefix(a, "--host=")
			hasHost = true
		default:
			_, _ = fmt.Fprintf(stderr, "unknown uninstall flag %q\n", a)
			return 1
		}
	}

	var hosts []hostdetect.HostID
	var err error
	if hasHost {
		hosts, err = hostdetect.ParseHostSelection(hostFlag)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "uninstall failed: %v\n", err)
			return 1
		}
	} else {
		hosts = []hostdetect.HostID{hostdetect.HostAntigravity}
	}

	results, err := installer.UninstallHosts(hosts, pluginDir, binDir, "")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "uninstall failed: %v\n", err)
		return 1
	}
	names := make([]string, 0, len(results))
	for _, hr := range results {
		names = append(names, string(hr.Host))
	}
	_, _ = fmt.Fprintf(stdout, "Uninstalled orchestrAR for hosts: %s\n", strings.Join(names, ", "))
	return 0
}

func resolveInstallHosts(hasHost bool, hostFlag, pluginDir string) ([]hostdetect.HostID, bool, error) {
	if hasHost {
		hosts, err := hostdetect.ParseHostSelection(hostFlag)
		return hosts, false, err
	}
	if pluginDir != "" {
		return []hostdetect.HostID{hostdetect.HostAntigravity}, false, nil
	}
	detected := hostdetect.Detect(hostdetect.DefaultEnv())
	if isTTY() {
		hosts, cancelled, err := installer.RunHostSelector(detected)
		return hosts, cancelled, err
	}
	var found []hostdetect.HostID
	for _, h := range detected {
		if h.Detected {
			found = append(found, h.ID)
		}
	}
	if len(found) == 0 {
		found = []hostdetect.HostID{hostdetect.HostAntigravity}
	}
	return found, false, nil
}

func isTTY() bool {
	inInfo, err := os.Stdin.Stat()
	if err != nil || inInfo.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	outInfo, err := os.Stdout.Stat()
	if err != nil || outInfo.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return true
}

func dirInPATH(dir string) bool {
	clean := filepath.Clean(dir)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(p) == clean {
			return true
		}
	}
	return false
}
