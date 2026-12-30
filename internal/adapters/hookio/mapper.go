// Package hookio defines the shared host-adapter contract and normalization
// helpers used by Antigravity, Claude Code, and Agent Plugins 1.1.0 adapters.
package hookio

import (
	"io"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// HookOutput is the host-formatted response emitted by a hook invocation.
type HookOutput struct {
	Stdout   []byte
	Stderr   string
	ExitCode int
}

// StopRequest is the host-agnostic input extracted from a Stop hook payload.
type StopRequest struct {
	ConversationID     string
	CWD                string
	ModelName          string
	Provider           string
	TerminationReason  string
	ContinuationActive bool
	// ShortCircuit instructs cmd_hook to allow stop immediately without running
	// stopgate verification (used by hosts whose continuation flag signals an
	// already-active Stop retry loop, e.g. Claude Code stop_hook_active and
	// Agent Plugins continuation_active).
	ShortCircuit bool
}

// StopResult is the host-agnostic outcome produced by stopgate evaluation.
type StopResult struct {
	Decision string
	Reason   string
}

// EventMeta carries common lifecycle metadata extracted from host stdin JSON.
type EventMeta struct {
	CWD            string
	ConversationID string
	SessionTitle   string
	Provider       string
	TranscriptPath string
	ArtifactDir    string
	ToolCallID     string
	ModelName      string
	ToolName       string
	StepIdx        int
}

// HostAdapter translates between a host CLI's hook wire format and orchestrAR's
// host-agnostic domain events and decisions.
type HostAdapter interface {
	Name() string
	ParsePreToolUse(raw []byte) (domain.Event, bool, error)
	ParsePostToolUse(raw []byte) (domain.Event, bool, error)
	ParseStop(raw []byte) (StopRequest, error)
	ParseSessionStart(raw []byte) (domain.Event, error)
	RenderPreDecision(d domain.Decision) HookOutput
	RenderPrePanic(r any) HookOutput
	RenderPostOutput() HookOutput
	RenderStopResult(res StopResult) HookOutput
	RenderSessionBanner(markdown string) HookOutput
}

// WriteOutput writes stderr and stdout buffers from out and returns its exit code.
func WriteOutput(out HookOutput, stdout, stderr io.Writer) int {
	if out.Stderr != "" && stderr != nil {
		_, _ = io.WriteString(stderr, out.Stderr)
	}
	if len(out.Stdout) > 0 && stdout != nil {
		_, _ = stdout.Write(out.Stdout)
	}
	return out.ExitCode
}
