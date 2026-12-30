package claudecode

import "github.com/pinedamg/orchestrAR/internal/adapters/hookio"

const (
	// MatcherShell is case-sensitive and covers Claude Code v2.1.314 Monitor tool.
	MatcherShell = "Bash|Monitor"
	// MatcherFiles is case-sensitive for file modification tools.
	MatcherFiles = "Edit|Write|MultiEdit"
)

// BuildSettingsHooks generates the Claude Code settings.json hooks block.
func BuildSettingsHooks(binPath string) map[string][]map[string]any {
	q := hookio.QuoteBinPath(binPath)
	sessionHook := map[string]any{
		"type":    "command",
		"command": q + " hook --session-start --format claude",
		"timeout": 10,
	}
	preHook := map[string]any{
		"type":      "command",
		"command":   q + " hook --pre --format claude",
		"timeout":   10,
		"onFailure": "block",
	}
	postHook := map[string]any{
		"type":    "command",
		"command": q + " hook --post-test --format claude",
		"timeout": 10,
	}
	stopHook := map[string]any{
		"type":    "command",
		"command": q + " hook --stop --format claude",
		"timeout": 30,
	}
	return map[string][]map[string]any{
		"SessionStart": {
			{
				"hooks": []map[string]any{sessionHook},
			},
		},
		"PreToolUse": {
			{
				"matcher": MatcherShell,
				"hooks":   []map[string]any{preHook},
			},
			{
				"matcher": MatcherFiles,
				"hooks":   []map[string]any{preHook},
			},
		},
		"PostToolUse": {
			{
				"matcher": MatcherShell,
				"hooks":   []map[string]any{postHook},
			},
		},
		"Stop": {
			{
				"hooks": []map[string]any{stopHook},
			},
		},
	}
}

// PluginManifest models .claude-plugin/plugin.json.
// Claude Code rejects "$schema" inside plugin.json, so it is intentionally omitted.
type PluginManifest struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

// BuildPluginManifest builds a Claude Code plugin manifest without "$schema".
func BuildPluginManifest(version string) PluginManifest {
	return PluginManifest{
		Name:        "orchestrar",
		Version:     version,
		Description: "Deterministic governance hooks for Claude Code",
	}
}
