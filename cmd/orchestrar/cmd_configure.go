package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/installer"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func cmdConfigure(args []string, stdout, stderr io.Writer) int {
	local := false
	preset := ""
	harnessesFlag := ""

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--local":
			local = true
		case a == "--preset":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(stderr, "flag --preset requires a value")
				return 1
			}
			preset = args[i+1]
			i++
		case strings.HasPrefix(a, "--preset="):
			preset = strings.TrimPrefix(a, "--preset=")
		case a == "--harnesses":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(stderr, "flag --harnesses requires a value")
				return 1
			}
			harnessesFlag = args[i+1]
			i++
		case strings.HasPrefix(a, "--harnesses="):
			harnessesFlag = strings.TrimPrefix(a, "--harnesses=")
		default:
			_, _ = fmt.Fprintf(stderr, "unknown configure flag %q\n", a)
			return 1
		}
	}

	targetPath := config.ResolveGlobalConfigPath()
	if local {
		cwd, err := os.Getwd()
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
			return 1
		}
		targetPath = filepath.Join(config.ResolveRepoRoot(cwd), config.ConfigFileName)
	}

	cfg, _, err := config.LoadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg = config.DefaultConfig()
		} else {
			_, _ = fmt.Fprintf(stderr, "configure failed: existing config %s is invalid: %v\n", targetPath, err)
			return 1
		}
	}

	if preset != "" || harnessesFlag != "" {
		cfg, err = applyConfigFlags(cfg, preset, harnessesFlag)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "configure failed: %v\n", err)
			return 1
		}
	} else if isTTY() {
		var cancelled bool
		cfg, cancelled, err = installer.RunHarnessConfigurator(cfg, targetPath, Version)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "configure failed: %v\n", err)
			return 1
		}
		if cancelled {
			_, _ = fmt.Fprintln(stdout, "Configuration cancelled.")
			return 0
		}
	} else {
		_, _ = fmt.Fprintln(stderr, "configure requires a TTY, or pass --preset <default|min|medium|max|custom> / --harnesses <csv|all|none>")
		return 1
	}

	raw, err := installer.MarshalConfigTOML(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "configure failed: %v\n", err)
		return 1
	}
	if err := ensureBackupOnce(targetPath); err != nil {
		_, _ = fmt.Fprintf(stderr, "configure failed: backup %s: %v\n", targetPath, err)
		return 1
	}
	if err := installer.WriteFileAtomic(targetPath, raw, 0o644); err != nil {
		_, _ = fmt.Fprintf(stderr, "configure failed: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Saved orchestrAR harness configuration to %s\n", targetPath)
	return 0
}

func ensureBackupOnce(path string) error {
	orig, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	bakPath := path + ".bak"
	if _, err := os.Stat(bakPath); err == nil {
		return nil
	}
	return installer.WriteFileAtomic(bakPath, orig, 0o644)
}

func applyConfigFlags(cfg domain.Config, preset, harnessesFlag string) (domain.Config, error) {
	var err error
	if preset != "" {
		cfg, err = installer.ApplyHarnessPreset(cfg, preset)
		if err != nil {
			return cfg, err
		}
	}
	if harnessesFlag != "" {
		sel, err := installer.ParseHarnessList(harnessesFlag)
		if err != nil {
			return cfg, err
		}
		cfg = installer.ApplyHarnessSelection(cfg, sel)
	}
	return cfg, nil
}
