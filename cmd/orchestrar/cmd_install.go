package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	orchestrar "github.com/pinedamg/orchestrAR"
	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/installer"
)

func cmdInstall(args []string, dataDir string, stdout, stderr io.Writer) int {
	var opts installer.Options
	opts.Version = Version
	opts.Bundle = orchestrar.PluginBundle

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--plugin-dir" && i+1 < len(args):
			opts.PluginDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--plugin-dir="):
			opts.PluginDir = strings.TrimPrefix(a, "--plugin-dir=")
		case a == "--bin-dir" && i+1 < len(args):
			opts.BinDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--bin-dir="):
			opts.BinDir = strings.TrimPrefix(a, "--bin-dir=")
		case a == "--force-config":
			opts.ForceConfig = true
		default:
			_, _ = fmt.Fprintf(stderr, "unknown install flag %q\n", a)
			return 1
		}
	}

	res, err := installer.Install(opts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "install failed: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(stdout, "Installed orchestrAR %s\n", res.Version)
	_, _ = fmt.Fprintf(stdout, "  plugin_dir: %s\n", res.PluginDir)
	_, _ = fmt.Fprintf(stdout, "  bin_path:   %s\n", res.BinPath)
	_, _ = fmt.Fprintf(stdout, "  cli_link:   %s\n", res.LinkPath)
	if !dirInPATH(res.BinDir) {
		_, _ = fmt.Fprintf(stderr, "WARNING: %s is not in PATH. Add it to your shell profile.\n", res.BinDir)
	}
	inspect.Health(res.PluginDir, dataDir, stdout, stderr)
	return 0
}

func cmdUninstall(args []string, stdout, stderr io.Writer) int {
	var pluginDir, binDir string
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
		default:
			_, _ = fmt.Fprintf(stderr, "unknown uninstall flag %q\n", a)
			return 1
		}
	}
	if err := installer.Uninstall(pluginDir, binDir); err != nil {
		_, _ = fmt.Fprintf(stderr, "uninstall failed: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "Uninstalled orchestrAR plugin and CLI link.")
	return 0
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
