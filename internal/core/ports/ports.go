package ports

import (
	"context"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// Harness evaluates a normalized governance event and returns a Decision.
type Harness interface {
	Name() string
	Supports(kind domain.EventKind) bool
	Evaluate(ctx context.Context, ev domain.Event) domain.Decision
}

// LanguageAdapter encapsulates stack-specific detection, pre-write checks,
// architecture checks, and default test commands.
type LanguageAdapter interface {
	Name() string
	Detect(repoRoot string) bool
	PreWrite(ctx context.Context, vf domain.VirtualFile, mode domain.ExecutionMode) domain.Decision
	ArchCheck(ctx context.Context, repoRoot string) domain.Decision
	TestCommand() []string
}

// RuleCompiler renders embedded semantic rule snippets into .agents/rules/.
type RuleCompiler interface {
	Available() []string
	Sync(repoRoot string, enabled []string) ([]string, error)
}

// TelemetryEntry is a single structured record written to the event sink.
type TelemetryEntry struct {
	TS             string              `json:"ts"`
	ConversationID string              `json:"conversation_id,omitempty"`
	StepIdx        int                 `json:"step_idx,omitempty"`
	Rule           string              `json:"rule"`
	Decision       domain.DecisionKind `json:"decision"`
	Reason         string              `json:"reason,omitempty"`
	LatencyMS      float64             `json:"latency_ms"`
	ToolMissing    string              `json:"tool_missing,omitempty"`
}

// EventSink persists governance telemetry entries.
type EventSink interface {
	Record(entry TelemetryEntry) error
}
