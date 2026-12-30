package domain

// ProtocolVersion is the current external harness JSON protocol version.
const ProtocolVersion = 1

// EventKind identifies the lifecycle event delivered to a harness.
type EventKind string

const (
	EventPreWrite     EventKind = "pre_write"
	EventPreCommand   EventKind = "pre_command"
	EventPostCommand  EventKind = "post_command"
	EventCheck        EventKind = "check"
	EventSessionStart EventKind = "session_start"
	EventStop         EventKind = "stop"
	EventCLIAudit     EventKind = "cli_audit"
)

// ExecutionMode distinguishes interactive PreToolUse hooks from fail-closed CI checks.
type ExecutionMode string

const (
	ModeHook  ExecutionMode = "hook"
	ModeCheck ExecutionMode = "check"
)

// VirtualFile represents the prospective state of a file before a write/edit lands on disk.
type VirtualFile struct {
	Path             string `json:"path"`
	Exists           bool   `json:"exists"`
	ExistingLines    int    `json:"existing_lines"`
	ProspectiveLines int    `json:"prospective_lines"`
	Content          string `json:"content"`
}

// Event is the host-agnostic input sent to harnesses and external commands.
type Event struct {
	ProtocolVersion int           `json:"protocol_version"`
	Kind            EventKind     `json:"kind"`
	Mode            ExecutionMode `json:"mode"`
	RepoRoot        string        `json:"repo_root,omitempty"`
	CWD             string        `json:"cwd"`
	ConversationID  string        `json:"conversation_id,omitempty"`
	SessionTitle    string        `json:"session_title,omitempty"`
	Provider        string        `json:"provider,omitempty"`
	TranscriptPath  string        `json:"transcript_path,omitempty"`
	ArtifactDir     string        `json:"artifact_dir,omitempty"`
	StepIdx         int           `json:"step_idx,omitempty"`
	ToolCallID      string        `json:"tool_call_id,omitempty"`
	ModelName       string        `json:"model_name,omitempty"`
	ToolName        string        `json:"tool_name,omitempty"`
	Command         string        `json:"command,omitempty"`
	IsDaemon        bool          `json:"is_daemon,omitempty"`
	ToolError       string        `json:"tool_error,omitempty"`
	BypassKind      string        `json:"bypass_kind,omitempty"`
	VirtualFile     *VirtualFile  `json:"virtual_file,omitempty"`
}
