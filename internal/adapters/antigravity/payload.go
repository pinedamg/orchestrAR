package antigravity

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	ToolWriteFile          = "write_file"
	ToolWriteToFile        = "write_to_file"
	ToolEditFile           = "edit_file"
	ToolReplaceFileContent = "replace_file_content"
	ToolRunCommand         = "run_command"
)

// ToolCall represents the nested toolCall object inside Antigravity's hook payloads.
type ToolCall struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// PreToolUsePayload mirrors the documented camelCase protojson contract from Antigravity hooks.md.
type PreToolUsePayload struct {
	ConversationID        string   `json:"conversationId"`
	WorkspacePaths        []string `json:"workspacePaths"`
	TranscriptPath        string   `json:"transcriptPath"`
	ArtifactDirectoryPath string   `json:"artifactDirectoryPath"`
	ModelName             string   `json:"modelName"`
	LastUserInput         string   `json:"lastUserInput"`
	HookEventName         string   `json:"hookEventName"`
	CWD                   string   `json:"cwd"`
	StepIdx               int      `json:"stepIdx"`
	ToolCall              ToolCall `json:"toolCall"`
}

// PostToolUsePayload mirrors Antigravity hooks.md PostToolUse stdin contract (includes error, never result).
type PostToolUsePayload struct {
	ConversationID        string   `json:"conversationId"`
	WorkspacePaths        []string `json:"workspacePaths"`
	TranscriptPath        string   `json:"transcriptPath"`
	ArtifactDirectoryPath string   `json:"artifactDirectoryPath"`
	ModelName             string   `json:"modelName"`
	LastUserInput         string   `json:"lastUserInput"`
	HookEventName         string   `json:"hookEventName"`
	CWD                   string   `json:"cwd"`
	StepIdx               int      `json:"stepIdx"`
	Error                 string   `json:"error"`
	ToolCall              ToolCall `json:"toolCall"`
}

// HookResponse is the strict protojson stdout contract accepted by Antigravity PreToolUse.
type HookResponse struct {
	Decision  string         `json:"decision"`
	Reason    string         `json:"reason,omitempty"`
	Overwrite map[string]any `json:"overwrite,omitempty"`
}

// StopPayload mirrors Antigravity hooks.md Stop stdin contract.
type StopPayload struct {
	ConversationID        string   `json:"conversationId"`
	WorkspacePaths        []string `json:"workspacePaths"`
	TranscriptPath        string   `json:"transcriptPath"`
	ArtifactDirectoryPath string   `json:"artifactDirectoryPath"`
	ModelName             string   `json:"modelName"`
	LastUserInput         string   `json:"lastUserInput"`
	HookEventName         string   `json:"hookEventName"`
	CWD                   string   `json:"cwd"`
	ExecutionNum          int      `json:"executionNum"`
	TerminationReason     string   `json:"terminationReason"`
	Error                 string   `json:"error"`
	FullyIdle             bool     `json:"fullyIdle"`
	ContinuationActive    bool     `json:"continuationActive"`
}

// StopResponse mirrors Antigravity hooks.md Stop stdout contract.
// Empty struct marshals to {} allowing the agent to stop normally.
type StopResponse struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// ParseStop decodes raw stdin JSON into a StopPayload.
func ParseStop(raw []byte) (StopPayload, error) {
	var p StopPayload
	if len(raw) == 0 {
		return p, nil
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("decode stop payload: %w", err)
	}
	return p, nil
}

// ParsePreToolUse decodes raw stdin JSON into a normalized domain.Event.
// It returns ok=false when the tool is not governed by orchestrAR (caller should allow).
func ParsePreToolUse(raw []byte) (domain.Event, bool, error) {
	if len(raw) == 0 {
		return domain.Event{}, false, nil
	}
	var p PreToolUsePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, false, fmt.Errorf("decode hook payload: %w", err)
	}

	ev := domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Mode:            domain.ModeHook,
		RepoRoot:        config.ResolveRepoRoot(p.CWD),
		CWD:             p.CWD,
		ConversationID:  p.ConversationID,
		TranscriptPath:  p.TranscriptPath,
		ArtifactDir:     p.ArtifactDirectoryPath,
		StepIdx:         p.StepIdx,
		ToolCallID:      p.ToolCall.ID,
		ModelName:       p.ModelName,
		ToolName:        p.ToolCall.Name,
		BypassKind:      detectEnvBypass(),
	}

	switch p.ToolCall.Name {
	case ToolWriteFile, ToolWriteToFile, ToolEditFile, ToolReplaceFileContent:
		ev.Kind = domain.EventPreWrite
		vf := BuildVirtualFile(p.ToolCall.Name, p.ToolCall.Args, p.CWD)
		if vf.Path == "" {
			return ev, false, nil
		}
		ev.VirtualFile = &vf
		return ev, true, nil
	case ToolRunCommand:
		ev.Kind = domain.EventPreCommand
		ev.Command = firstString(p.ToolCall.Args, "CommandLine", "commandLine", "command")
		ev.IsDaemon = firstBool(p.ToolCall.Args, "IsDaemon", "isDaemon")
		if ev.Command == "" {
			return ev, false, nil
		}
		return ev, true, nil
	default:
		return ev, false, nil
	}
}

// ParsePostToolUse decodes Antigravity PostToolUse stdin JSON into a post_command Event.
// Only run_command calls are tracked; other tools return ok=false.
func ParsePostToolUse(raw []byte) (domain.Event, bool, error) {
	if len(raw) == 0 {
		return domain.Event{}, false, nil
	}
	var p PostToolUsePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, false, fmt.Errorf("decode post-tool payload: %w", err)
	}
	if p.ToolCall.Name != ToolRunCommand {
		return domain.Event{}, false, nil
	}
	cmd := firstString(p.ToolCall.Args, "CommandLine", "commandLine", "command")
	if cmd == "" {
		return domain.Event{}, false, nil
	}
	return domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Kind:            domain.EventPostCommand,
		Mode:            domain.ModeHook,
		RepoRoot:        config.ResolveRepoRoot(p.CWD),
		CWD:             p.CWD,
		ConversationID:  p.ConversationID,
		TranscriptPath:  p.TranscriptPath,
		ArtifactDir:     p.ArtifactDirectoryPath,
		StepIdx:         p.StepIdx,
		ToolCallID:      p.ToolCall.ID,
		ModelName:       p.ModelName,
		ToolName:        p.ToolCall.Name,
		Command:         cmd,
		IsDaemon:        firstBool(p.ToolCall.Args, "IsDaemon", "isDaemon"),
		ToolError:       p.Error,
	}, true, nil
}

// RenderHookResponse converts a domain.Decision into Antigravity's strict PreToolUse stdout JSON.
// Warning decisions map to "allow" (never "warn") and are written to warnOut (typically stderr).
func RenderHookResponse(d domain.Decision, warnOut io.Writer) HookResponse {
	switch d.Kind {
	case domain.DecisionDeny:
		return HookResponse{Decision: string(domain.DecisionDeny), Reason: d.Reason}
	case domain.DecisionForceAsk:
		return HookResponse{Decision: string(domain.DecisionForceAsk), Reason: d.Reason}
	case domain.DecisionWarn:
		if warnOut != nil && d.Reason != "" {
			_, _ = fmt.Fprintf(warnOut, "[orchestrAR warning] %s\n", d.Reason)
		}
		return HookResponse{Decision: string(domain.DecisionAllow), Overwrite: d.Overwrite}
	default:
		return HookResponse{Decision: string(domain.DecisionAllow), Overwrite: d.Overwrite}
	}
}
