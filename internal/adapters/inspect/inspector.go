package inspect

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// Status prints read-only global plugin state, PLUGIN_DATA, active repo config,
// enabled harnesses/languages, and synced semantic rules.
func Status(cwd, dataDir string, out io.Writer) int {
	repoRoot := config.ResolveRepoRoot(cwd)
	resolvedData := config.ResolvePluginDataDir(dataDir)
	pluginDir := config.ResolveInstalledPluginDir()
	installKind, binState := inspectPluginDir(pluginDir)

	cfg, cfgPath, cfgErr := config.Load(repoRoot)
	cfgLabel := cfgPath
	if cfgLabel == "" {
		cfgLabel = "zero-config (defaults)"
	}
	if cfgErr != nil {
		cfgLabel = fmt.Sprintf("error (%v)", cfgErr)
	}

	_, _ = fmt.Fprintf(out, "orchestrAR Status\n")
	_, _ = fmt.Fprintf(out, "  plugin_dir:   %s (%s, binary=%s)\n", pluginDir, installKind, binState)
	if agyLine := agyPluginStatusLine(); agyLine != "" {
		_, _ = fmt.Fprintf(out, "  agy_plugin:   %s\n", agyLine)
	}
	_, _ = fmt.Fprintf(out, "  plugin_data:  %s\n", resolvedData)
	_, _ = fmt.Fprintf(out, "  repo_root:    %s\n", repoRoot)
	_, _ = fmt.Fprintf(out, "  config:       %s\n", cfgLabel)
	_, _ = fmt.Fprintf(out, "  harnesses:    %s\n", strings.Join(enabledHarnessNames(cfg), ", "))
	_, _ = fmt.Fprintf(out, "  languages:    %s\n", strings.Join(enabledLanguageNames(cfg), ", "))
	_, _ = fmt.Fprintf(out, "  rules_synced: %s\n", syncedRulesSummary(repoRoot, cfg.Rules.Enabled))
	return 0
}

// State prints active TDD RED-Lock and semantic-breaker state for the current repo.
func State(cwd, dataDir string, out io.Writer) int {
	repoRoot := config.ResolveRepoRoot(cwd)
	cfg, _, _ := config.Load(repoRoot)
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

// Health verifies plugin manifest validation, required PATH tools, PLUGIN_DATA writability,
// and events.jsonl freshness. Returns 1 on critical failures.
func Health(cwd, dataDir string, out, errOut io.Writer) int {
	repoRoot := config.ResolveRepoRoot(cwd)
	cfg, _, _ := config.Load(repoRoot)
	resolvedData := config.ResolvePluginDataDir(dataDir)
	criticalFails := 0

	_, _ = fmt.Fprintf(out, "orchestrAR Health\n")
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

	if cfg.Languages.Go.Enabled {
		for _, tool := range cfg.Languages.Go.RequiredTools {
			if bin := config.FindToolBinary(tool); bin == "" {
				criticalFails++
				_, _ = fmt.Fprintf(errOut, "  [FAIL] required tool %q not found in PATH\n", tool)
			} else {
				_, _ = fmt.Fprintf(out, "  [OK]   tool %s: %s\n", tool, bin)
			}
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

func inspectPluginDir(dir string) (string, string) {
	if dir == "" {
		return "unknown", "missing"
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "not-installed", "missing"
	}
	kind := "copy"
	if info.Mode()&os.ModeSymlink != 0 {
		kind = "symlink"
	}
	binPath := filepath.Join(dir, "bin", "orchestrar")
	if bInfo, bErr := os.Stat(binPath); bErr == nil && !bInfo.IsDir() {
		return kind, "present"
	}
	return kind, "missing"
}

func agyPluginStatusLine() string {
	agyBin := config.FindToolBinary("agy")
	if agyBin == "" {
		return ""
	}
	out, err := exec.Command(agyBin, "plugins", "list").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "- orchestrar ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "- "))
		}
	}
	return "not registered in agy plugins list"
}

func validatePluginTarget(repoRoot string) (string, bool) {
	agyBin := config.FindToolBinary("agy")
	if agyBin == "" {
		return "", true
	}
	target := ""
	for _, cand := range []string{repoRoot, config.ResolveInstalledPluginDir()} {
		if cand != "" {
			if _, err := os.Stat(filepath.Join(cand, "plugin.json")); err == nil {
				target = cand
				break
			}
		}
	}
	if target == "" {
		return "", true
	}
	var out bytes.Buffer
	cmd := exec.Command(agyBin, "plugin", "validate", target, "--strict", "--json")
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(out.String()), false
	}
	var parsed struct {
		Name     string `json:"name"`
		Findings []struct {
			Severity string `json:"severity"`
		} `json:"findings"`
	}
	if json.Unmarshal(out.Bytes(), &parsed) == nil && parsed.Name != "" {
		return fmt.Sprintf("%s valid (%d note(s))", parsed.Name, len(parsed.Findings)), true
	}
	return "valid", true
}

func checkWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".health-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_ = tmp.Close()
	return os.Remove(name)
}

func enabledHarnessNames(cfg domain.Config) []string {
	out := []string{"line_budget", "shell_safety"}
	if cfg.TDD.Mode == "red-lock" {
		out = append(out, "tdd_red_lock")
	}
	if cfg.SpecGate.Enabled {
		out = append(out, "bdd_spec_gate")
	}
	if cfg.Breaker.Enabled {
		out = append(out, "semantic_breaker")
	}
	for _, ext := range cfg.Harnesses.External {
		if ext.Enabled {
			out = append(out, "ext:"+ext.Name)
		}
	}
	return out
}

func enabledLanguageNames(cfg domain.Config) []string {
	var out []string
	if cfg.Languages.Go.Enabled {
		out = append(out, "go")
	}
	if len(out) == 0 {
		return []string{"none"}
	}
	return out
}

func syncedRulesSummary(repoRoot string, enabled []string) string {
	if len(enabled) == 0 {
		return "none configured"
	}
	present := 0
	for _, name := range enabled {
		p := filepath.Join(repoRoot, ".agents", "rules", "orchestrar-"+name+".md")
		if _, err := os.Stat(p); err == nil {
			present++
		}
	}
	return fmt.Sprintf("%d/%d in .agents/rules/", present, len(enabled))
}
