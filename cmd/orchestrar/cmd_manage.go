package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/rules"
)

func cmdSync(stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	cfg, _, err := config.Load(cwd)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config: %v\n", err)
		return 1
	}
	written, err := rules.NewCompiler().Sync(cwd, cfg.Rules.Enabled)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "sync: %v\n", err)
		return 1
	}
	for _, p := range written {
		_, _ = fmt.Fprintf(stdout, "synced %s\n", p)
	}
	return 0
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	force := false
	preset := "off"
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--force" {
			force = true
		} else if a == "--preset" && i+1 < len(args) {
			preset = args[i+1]
			i++
		} else if strings.HasPrefix(a, "--preset=") {
			preset = strings.TrimPrefix(a, "--preset=")
		}
	}
	switch preset {
	case "off", "hexagonal", "clean", "custom":
	default:
		_, _ = fmt.Fprintf(stderr, "invalid preset %q (valid: off, hexagonal, clean, custom)\n", preset)
		return 1
	}

	target := config.ConfigFileName
	if _, err := os.Stat(target); err == nil && !force {
		_, _ = fmt.Fprintf(stderr, "%s already exists (use --force to overwrite)\n", target)
		return 1
	}
	if err := os.WriteFile(target, []byte(config.StarterTOMLWithPreset(preset)), 0o644); err != nil {
		_, _ = fmt.Fprintf(stderr, "write %s: %v\n", target, err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "created %s (preset=%s)\n", target, preset)
	return 0
}
