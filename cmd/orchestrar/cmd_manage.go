package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/harnesses"
	"github.com/pinedamg/orchestrAR/internal/adapters/installer"
	"github.com/pinedamg/orchestrAR/internal/adapters/rules"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const (
	defaultUnlockTTL = 15 * time.Minute
	maxUnlockTTL     = 4 * time.Hour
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
	if err := installer.WriteFileAtomic(target, []byte(config.StarterTOMLWithPreset(preset)), 0o644); err != nil {
		_, _ = fmt.Fprintf(stderr, "write %s: %v\n", target, err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "created %s (preset=%s)\n", target, preset)
	return 0
}

func cmdUnlock(args []string, dataDir string, stdout, stderr io.Writer) int {
	ttl := defaultUnlockTTL
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--ttl" && i+1 < len(args) {
			d, err := time.ParseDuration(args[i+1])
			if err != nil || d <= 0 || d > maxUnlockTTL {
				_, _ = fmt.Fprintf(stderr, "invalid --ttl %q (use duration like 15m, max 4h)\n", args[i+1])
				return 1
			}
			ttl = d
			i++
		} else if strings.HasPrefix(a, "--ttl=") {
			raw := strings.TrimPrefix(a, "--ttl=")
			d, err := time.ParseDuration(raw)
			if err != nil || d <= 0 || d > maxUnlockTTL {
				_, _ = fmt.Fprintf(stderr, "invalid --ttl %q (use duration like 15m, max 4h)\n", raw)
				return 1
			}
			ttl = d
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	repoRoot := config.ResolveRepoRoot(cwd)
	store := state.NewFileStore(dataDir)
	st, err := store.Load(repoRoot, ports.RepoPolicyConvID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "load policy: %v\n", err)
		return 1
	}
	if st.Policy == nil {
		st.Policy = &ports.RepoPolicyState{Mode: harnesses.ModeNormal}
	}
	expires := time.Now().Add(ttl)
	st.Policy.UnlockUntilUnix = expires.Unix()
	if err := store.Save(st); err != nil {
		_, _ = fmt.Fprintf(stderr, "save lease: %v\n", err)
		return 1
	}
	if cfg, _, cfgErr := config.Load(repoRoot); cfgErr == nil {
		recordCLIAuditTelemetry(cfg, dataDir, repoRoot, "unlock_lease", "anti_cheat_guard", fmt.Sprintf("unlocked governance files for %s", ttl))
	}
	_, _ = fmt.Fprintf(stdout, "unlocked %s for %s (expires %s)\n", repoRoot, ttl, expires.UTC().Format(time.RFC3339))
	return 0
}

func cmdMode(args []string, dataDir string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: orchestrar mode <normal | fix>")
		return 1
	}
	mode := strings.ToLower(strings.TrimSpace(args[0]))
	if mode != harnesses.ModeNormal && mode != harnesses.ModeFix {
		_, _ = fmt.Fprintf(stderr, "invalid mode %q (valid: normal, fix)\n", args[0])
		return 1
	}

	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	repoRoot := config.ResolveRepoRoot(cwd)
	store := state.NewFileStore(dataDir)
	st, err := store.Load(repoRoot, ports.RepoPolicyConvID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "load policy: %v\n", err)
		return 1
	}
	if st.Policy == nil {
		st.Policy = &ports.RepoPolicyState{}
	}
	st.Policy.Mode = mode
	if err := store.Save(st); err != nil {
		_, _ = fmt.Fprintf(stderr, "save mode: %v\n", err)
		return 1
	}
	if cfg, _, cfgErr := config.Load(repoRoot); cfgErr == nil {
		recordCLIAuditTelemetry(cfg, dataDir, repoRoot, "mode_"+mode, "anti_cheat_guard", fmt.Sprintf("mode set to %s", mode))
	}
	_, _ = fmt.Fprintf(stdout, "mode set to %s for %s\n", mode, repoRoot)
	return 0
}
