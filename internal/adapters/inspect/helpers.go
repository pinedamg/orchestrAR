package inspect

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/golang"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/python"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/ruby"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/typescript"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

type langEntry struct {
	adapter  ports.LanguageAdapter
	required []string
}

func configuredLanguages(cfg domain.Config) []langEntry {
	var out []langEntry
	if cfg.Languages.Go.Enabled {
		out = append(out, langEntry{golang.NewAdapter(cfg.Languages.Go), cfg.Languages.Go.RequiredTools})
	}
	if cfg.Languages.Python.Enabled {
		out = append(out, langEntry{python.NewAdapter(cfg.Languages.Python), cfg.Languages.Python.RequiredTools})
	}
	if cfg.Languages.Ruby.Enabled {
		out = append(out, langEntry{ruby.NewAdapter(cfg.Languages.Ruby), cfg.Languages.Ruby.RequiredTools})
	}
	if cfg.Languages.TypeScript.Enabled {
		out = append(out, langEntry{typescript.NewAdapter(cfg.Languages.TypeScript), cfg.Languages.TypeScript.RequiredTools})
	}
	return out
}

func enabledLanguageSummaries(cfg domain.Config, repoRoot string) []string {
	entries := configuredLanguages(cfg)
	if len(entries) == 0 {
		return []string{"none"}
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		name := e.adapter.Name()
		if e.adapter.Detect(repoRoot) {
			name += " (active)"
		}
		out = append(out, name)
	}
	return out
}

func detectedRequiredTools(cfg domain.Config, repoRoot string) []string {
	seen := map[string]bool{}
	var tools []string
	for _, e := range configuredLanguages(cfg) {
		if !e.adapter.Detect(repoRoot) {
			continue
		}
		for _, t := range e.required {
			if t != "" && !seen[t] {
				seen[t] = true
				tools = append(tools, t)
			}
		}
	}
	return tools
}

// EnabledHarnessNames returns the configured active guardrail names for cfg.
func EnabledHarnessNames(cfg domain.Config) []string {
	return enabledHarnessNames(cfg)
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
	if cfg.AntiCheat.Enabled {
		out = append(out, "anti_cheat_guard")
	}
	if cfg.Stop.Enabled {
		out = append(out, "stop_gate")
	}
	preset := strings.ToLower(strings.TrimSpace(cfg.Architecture.Preset))
	if preset != "" && preset != "off" {
		out = append(out, fmt.Sprintf("arch_layers(%s)", preset))
	} else if len(cfg.Architecture.Layers) > 0 {
		out = append(out, "arch_layers(custom)")
	}
	for _, ext := range cfg.Harnesses.External {
		if ext.Enabled {
			out = append(out, "ext:"+ext.Name)
		}
	}
	return out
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
