package agentplugins

import "github.com/pinedamg/orchestrAR/internal/adapters/hookio"

const (
	// SpecVersion is the portable Agent Plugins specification version.
	SpecVersion = "1.1.0"
	// PluginSchemaURL is the mandatory $schema URL for portable root plugin.json.
	PluginSchemaURL = "https://agent-plugins.org/schemas/1.1.0/plugin.schema.json"
	// HooksSchemaURL is the mandatory $schema URL for portable root hooks.json.
	HooksSchemaURL = "https://agent-plugins.org/schemas/1.1.0/hooks.schema.json"
)

// PluginManifest models the portable Agent Plugins 1.1.0 root plugin.json.
// Intentionally omits mcpServers.
type PluginManifest struct {
	Schema      string `json:"$schema"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Hooks       string `json:"hooks,omitempty"`
}

// BuildPluginManifest builds a portable Agent Plugins 1.1.0 plugin.json manifest.
func BuildPluginManifest(version string) PluginManifest {
	return PluginManifest{
		Schema:      PluginSchemaURL,
		Name:        "orchestrar",
		Version:     version,
		Description: "Deterministic governance hooks for Agent Plugins 1.1.0 hosts",
		Hooks:       "./hooks.json",
	}
}

// HookEntry describes a single portable hook command.
type HookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

// HooksManifest models the portable Agent Plugins 1.1.0 root hooks.json.
type HooksManifest struct {
	Schema string                 `json:"$schema"`
	Hooks  map[string][]HookEntry `json:"hooks"`
}

// BuildHooksManifest builds a portable Agent Plugins 1.1.0 hooks.json manifest.
func BuildHooksManifest(binPath string) HooksManifest {
	q := hookio.QuoteBinPath(binPath)
	return HooksManifest{
		Schema: HooksSchemaURL,
		Hooks: map[string][]HookEntry{
			"SessionStart": {
				{
					Type:    "command",
					Command: q + " hook --session-start --format agentplugins",
					Timeout: 10,
				},
			},
			"PreToolUse": {
				{
					Type:    "command",
					Command: q + " hook --pre --format agentplugins",
					Timeout: 10,
				},
			},
			"PostToolUse": {
				{
					Type:    "command",
					Command: q + " hook --post-test --format agentplugins",
					Timeout: 10,
				},
			},
			"Stop": {
				{
					Type:    "command",
					Command: q + " hook --stop --format agentplugins",
					Timeout: 30,
				},
			},
		},
	}
}

// BuildCodexHooks generates direct ~/.codex/hooks.json entries as a workaround
// for openai/codex#47925 where some Codex builds ignore extensions.com.openai.hooks
// inside portable root plugin.json.
func BuildCodexHooks(binPath string) map[string][]map[string]any {
	q := hookio.QuoteBinPath(binPath)
	return map[string][]map[string]any{
		"SessionStart": {
			{
				"hooks": []map[string]any{
					{
						"type":    "command",
						"command": q + " hook --session-start --format codex",
						"timeout": 10,
					},
				},
			},
		},
		"PreToolUse": {
			{
				"hooks": []map[string]any{
					{
						"type":    "command",
						"command": q + " hook --pre --format codex",
						"timeout": 10,
					},
				},
			},
		},
		"PostToolUse": {
			{
				"hooks": []map[string]any{
					{
						"type":    "command",
						"command": q + " hook --post-test --format codex",
						"timeout": 10,
					},
				},
			},
		},
		"Stop": {
			{
				"hooks": []map[string]any{
					{
						"type":    "command",
						"command": q + " hook --stop --format codex",
						"timeout": 30,
					},
				},
			},
		},
	}
}
