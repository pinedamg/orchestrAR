package inspect

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

// Status prints read-only global plugin state, PLUGIN_DATA, active repo config,
// enabled harnesses/languages, and synced semantic rules.
func Status(cwd, dataDir string, out io.Writer) int {
	repoRoot := config.ResolveRepoRoot(cwd)
	resolvedData := config.ResolvePluginDataDir(dataDir)
	pluginDir := config.ResolveInstalledPluginDir()
	installKind, binState := inspectPluginDir(pluginDir)

	cfg, cfgPath, cfgErr := config.Load(cwd)
	cfgLabel := cfgPath
	if cfgLabel == "" {
		cfgLabel = "zero-config (defaults)"
	}
	if cfgErr != nil {
		cfgLabel = fmt.Sprintf("error (%v)", cfgErr)
	}
	hosts := hostdetect.Detect(hostdetect.DefaultEnv())

	_, _ = fmt.Fprintf(out, "orchestrAR Status\n")
	_, _ = fmt.Fprintf(out, "  plugin_dir:   %s (%s, binary=%s)\n", pluginDir, installKind, binState)
	if agyLine := agyPluginStatusLine(); agyLine != "" {
		_, _ = fmt.Fprintf(out, "  agy_plugin:   %s\n", agyLine)
	}
	_, _ = fmt.Fprintf(out, "  plugin_data:  %s\n", resolvedData)
	_, _ = fmt.Fprintf(out, "  repo_root:    %s\n", repoRoot)
	_, _ = fmt.Fprintf(out, "  config:       %s\n", cfgLabel)
	_, _ = fmt.Fprintf(out, "  hosts:        %s\n", formatHostSummaries(hosts))
	_, _ = fmt.Fprintf(out, "  harnesses:    %s\n", strings.Join(statusHarnessNames(cfg), ", "))
	_, _ = fmt.Fprintf(out, "  languages:    %s\n", strings.Join(enabledLanguageSummaries(cfg, repoRoot), ", "))
	_, _ = fmt.Fprintf(out, "  rules_synced: %s\n", syncedRulesSummary(repoRoot, cfg.Rules.Enabled))
	return 0
}

// State prints active TDD RED-Lock and semantic-breaker state for the current repo.
func State(cwd, dataDir string, out io.Writer) int {
	repoRoot := config.ResolveRepoRoot(cwd)
	cfg, _, _ := config.Load(cwd)
	store := state.NewFileStore(dataDir)
	sessions, err := store.ListByRepo(repoRoot)
	if err != nil {
		_, _ = fmt.Fprintf(out, "state error: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(out, "orchestrAR State (%s)\n", repoRoot)
	_, _ = fmt.Fprintf(out, "  state_dir: %s\n", store.Dir())
	if len(sessions) == 0 {
		_, _ = fmt.Fprintf(out, "  sessions:  none (TDD RED-Lock: NONE, semantic-breaker: idle)\n")
		return 0
	}

	now := time.Now().Unix()
	win := int64(cfg.TDD.RedWindowSeconds)
	if win <= 0 {
		win = config.DefaultRedWindowSec
	}
	for _, st := range sessions {
		if st.ConversationID == ports.RepoPolicyConvID {
			mode := "normal"
			unlockDesc := "locked"
			if st.Policy != nil {
				if st.Policy.Mode != "" {
					mode = st.Policy.Mode
				}
				if rem := st.Policy.UnlockUntilUnix - now; rem > 0 {
					unlockDesc = fmt.Sprintf("ACTIVE (%ds remaining)", rem)
				}
			}
			_, _ = fmt.Fprintf(out, "  [policy] mode=%s | unlock=%s\n", mode, unlockDesc)
			continue
		}
		tddDesc := "NONE"
		if st.TDD != nil {
			rem := win - (now - st.TDD.RedAtUnix)
			if rem > 0 {
				tddDesc = fmt.Sprintf("ACTIVE (%ds remaining, cmd=%q)", rem, st.TDD.Command)
			} else {
				tddDesc = fmt.Sprintf("EXPIRED (%ds ago, cmd=%q)", -rem, st.TDD.Command)
			}
		}
		brkDesc := "idle"
		if st.Breaker != nil {
			brkDesc = fmt.Sprintf("stagnant=%d digest=%s", st.Breaker.StagnantCount, st.Breaker.LastDigest)
		}
		_, _ = fmt.Fprintf(out, "  [%s] tdd=%s | breaker=%s\n", st.ConversationID, tddDesc, brkDesc)
	}
	return 0
}

// Health verifies plugin manifest validation, required PATH tools for detected stacks,
// PLUGIN_DATA writability, and events.jsonl freshness. Returns 1 on critical failures.
func Health(cwd, dataDir string, out, errOut io.Writer) int {
	repoRoot := config.ResolveRepoRoot(cwd)
	cfg, _, _ := config.Load(cwd)
	resolvedData := config.ResolvePluginDataDir(dataDir)
	criticalFails := 0

	_, _ = fmt.Fprintf(out, "orchestrAR Health\n")
	hosts := hostdetect.Detect(hostdetect.DefaultEnv())
	_, _ = fmt.Fprintf(out, "  [INFO] hosts: %s\n", formatHostSummaries(hosts))
	if err := checkWritableDir(resolvedData); err != nil {
		criticalFails++
		_, _ = fmt.Fprintf(errOut, "  [FAIL] plugin_data writable (%s): %v\n", resolvedData, err)
	} else {
		_, _ = fmt.Fprintf(out, "  [OK]   plugin_data writable: %s\n", resolvedData)
	}

	eventsPath := telemetry.EventsPath(dataDir)
	if info, err := os.Stat(eventsPath); err != nil {
		_, _ = fmt.Fprintf(out, "  [WARN] events.jsonl missing: %s\n", eventsPath)
	} else if info.Size() == 0 {
		_, _ = fmt.Fprintf(out, "  [WARN] events.jsonl is empty: %s\n", eventsPath)
	} else {
		_, _ = fmt.Fprintf(out, "  [OK]   events.jsonl: %d bytes (age %s)\n", info.Size(), time.Since(info.ModTime()).Round(time.Second))
	}

	for _, tool := range detectedRequiredTools(cfg, repoRoot) {
		if bin := config.FindToolBinary(tool); bin == "" {
			criticalFails++
			_, _ = fmt.Fprintf(errOut, "  [FAIL] required tool %q not found in PATH\n", tool)
		} else {
			_, _ = fmt.Fprintf(out, "  [OK]   tool %s: %s\n", tool, bin)
		}
	}

	if msg, ok := validatePluginTarget(repoRoot); msg != "" {
		if ok {
			_, _ = fmt.Fprintf(out, "  [OK]   agy plugin validate: %s\n", msg)
		} else {
			criticalFails++
			_, _ = fmt.Fprintf(errOut, "  [FAIL] agy plugin validate: %s\n", msg)
		}
	}

	if criticalFails > 0 {
		return 1
	}
	return 0
}
