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

// TelemetrySchemaVersion is the current JSONL telemetry record schema version.
const TelemetrySchemaVersion = 2

// HarnessEval captures a single harness or language-adapter evaluation inside a hook call.
type HarnessEval struct {
	Name      string              `json:"h"`
	Decision  domain.DecisionKind `json:"d"`
	LatencyUS int64               `json:"us"`
}

// TelemetryEntry is a single structured record written to the event sink.
// Schema v1 fields remain unchanged for full backward compatibility.
type TelemetryEntry struct {
	SchemaVersion  int                 `json:"v,omitempty"`
	TS             string              `json:"ts"`
	HookKind       string              `json:"hook_kind,omitempty"`
	Repo           string              `json:"repo,omitempty"`
	Folder         string              `json:"folder,omitempty"`
	ConversationID string              `json:"conversation_id,omitempty"`
	SessionTitle   string              `json:"session_title,omitempty"`
	Provider       string              `json:"provider,omitempty"`
	StepIdx        int                 `json:"step_idx,omitempty"`
	ToolCallID     string              `json:"tool_call_id,omitempty"`
	Model          string              `json:"model,omitempty"`
	ToolName       string              `json:"tool_name,omitempty"`
	Target         string              `json:"target,omitempty"`
	LinesDelta     int                 `json:"lines_delta,omitempty"`
	ContentHash    string              `json:"content_hash,omitempty"`
	Rule           string              `json:"rule"`
	Decision       domain.DecisionKind `json:"decision"`
	Reason         string              `json:"reason,omitempty"`
	LatencyMS      float64             `json:"latency_ms"`
	ToolMissing    string              `json:"tool_missing,omitempty"`
	BypassKind     string              `json:"bypass_kind,omitempty"`
	StopLevel      string              `json:"stop_level,omitempty"`
	StopAttempt    int                 `json:"stop_attempt,omitempty"`
	Evaluated      []HarnessEval       `json:"eval,omitempty"`
	Summary        string              `json:"summary,omitempty"`
}

// EventSink persists governance telemetry entries.
type EventSink interface {
	Record(entry TelemetryEntry) error
}

// TDDState tracks the most recent verified RED test failure for a session/repo.
type TDDState struct {
	RedAtUnix      int64  `json:"red_at_unix"`
	Command        string `json:"command"`
	Error          string `json:"error,omitempty"`
	PendingStepIdx int    `json:"pending_step_idx,omitempty"`
	PendingAtUnix  int64  `json:"pending_at_unix,omitempty"`
	TranscriptPath string `json:"transcript_path,omitempty"`
}

// BreakerState tracks stagnant repeated actions and git digest for a session/repo.
type BreakerState struct {
	StagnantCount int      `json:"stagnant_count"`
	LastDigest    string   `json:"last_digest,omitempty"`
	RecentActions []string `json:"recent_actions,omitempty"`
}

// RepoPolicyConvID is the synthetic conversation key holding repo-wide anti-cheat policy state.
const RepoPolicyConvID = "_repo"

// RepoPolicyState stores repo-wide mode and timed unlock lease state.
type RepoPolicyState struct {
	Mode            string `json:"mode,omitempty"`
	UnlockUntilUnix int64  `json:"unlock_until_unix,omitempty"`
}

// SessionState stores lightweight per-(repo, conversation) governance state.
type SessionState struct {
	RepoRoot       string           `json:"repo_root"`
	ConversationID string           `json:"conversation_id"`
	UpdatedAtUnix  int64            `json:"updated_at_unix"`
	TDD            *TDDState        `json:"tdd,omitempty"`
	Breaker        *BreakerState    `json:"breaker,omitempty"`
	Policy         *RepoPolicyState `json:"policy,omitempty"`
	StopRetries    int              `json:"stop_retries,omitempty"`
}

// StateStore persists per-session governance state using atomic JSON files.
type StateStore interface {
	Load(repoRoot, convID string) (SessionState, error)
	Save(st SessionState) error
	ListByRepo(repoRoot string) ([]SessionState, error)
}
