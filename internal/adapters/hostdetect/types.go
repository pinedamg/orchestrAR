// Package hostdetect discovers installed AI coding agent hosts (Antigravity,
// Claude Code, Codex CLI) in a testable, mockable manner.
package hostdetect

import "os"

// HostID identifies a supported coding-agent host CLI.
type HostID string

const (
	HostAntigravity HostID = "antigravity"
	HostClaude      HostID = "claude"
	HostCodex       HostID = "codex"
)

// HostStatus summarizes detection state and install target for a single host.
type HostStatus struct {
	ID          HostID
	DisplayName string
	Detected    bool
	Reason      string
	TargetPath  string
	DirFound    bool
	BinPath     string
}

// Env encapsulates filesystem and environment inputs so detection is fully
// testable with t.TempDir() and mock PATH entries.
type Env struct {
	HomeDir string
	PathEnv string
	StatFn  func(string) (os.FileInfo, error)
}

// DefaultEnv returns an Env populated from the current process environment.
func DefaultEnv() Env {
	home, _ := os.UserHomeDir()
	return Env{
		HomeDir: home,
		PathEnv: os.Getenv("PATH"),
		StatFn:  os.Stat,
	}
}
