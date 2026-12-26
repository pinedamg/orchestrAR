package orchestrar

import "embed"

// PluginBundle embeds all static Antigravity plugin assets, schemas, skills,
// workflows, and sidecars so `orchestrar install` works from a single binary.
//
//go:embed plugin.json hooks.json orchestrar.toml assets schemas skills workflows sidecars
var PluginBundle embed.FS
