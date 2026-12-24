package agentplugins

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	ProfileFileModify = "file.modify"
	ProfileFileRead   = "file.read"
	ProfileShell      = "shell"
	ProfileMCP        = "mcp"
	ProfileWebFetch   = "web.fetch"
	ProfileWebSearch  = "web.search"
)

// FilePayload carries normalized file content for tool_profile="file.modify".
type FilePayload struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Exists  bool   `json:"exists"`
}

// PreToolUsePayload mirrors the portable Agent Plugins 1.1.0 PreToolUse contract.
type PreToolUsePayload struct {
	ConversationID string      `json:"conversation_id"`
	CWD            string      `json:"cwd"`
	ToolProfile    string      `json:"tool_profile"`
	ToolName       string      `json:"tool_name"`
	Command        string      `json:"command"`
	IsDaemon       bool        `json:"is_daemon"`
	File           FilePayload `json:"file"`
}

// PreResponse is the portable Agent Plugins 1.1.0 PreToolUse stdout decision.
type PreResponse struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

// StopPayload mirrors the portable Agent Plugins 1.1.0 Stop contract.
type StopPayload struct {
	ConversationID     string `json:"conversation_id"`
	CWD                string `json:"cwd"`
	TerminationReason  string `json:"termination_reason"`
	ContinuationActive bool   `json:"continuation_active"`
}

// StopResponse mirrors the portable Agent Plugins 1.1.0 Stop stdout contract.
type StopResponse struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// ParsePreToolUse converts an Agent Plugins 1.1.0 PreToolUse JSON payload into a domain.Event.
// Returns ok=false for non-governed profiles (file.read, mcp, web.fetch, web.search).
func ParsePreToolUse(raw []byte) (domain.Event, bool, error) {
	if len(raw) == 0 {
		return domain.Event{}, false, nil
	}
	var p PreToolUsePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, false, fmt.Errorf("decode agentplugins payload: %w", err)
	}

	ev := domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Mode:            domain.ModeHook,
		CWD:             p.CWD,
		ConversationID:  p.ConversationID,
		ToolName:        p.ToolName,
	}

	switch strings.ToLower(strings.TrimSpace(p.ToolProfile)) {
	case ProfileFileModify:
		if strings.TrimSpace(p.File.Path) == "" {
			return ev, false, nil
		}
		ev.Kind = domain.EventPreWrite
		lines := antigravity.CountLines(p.File.Content)
		ev.VirtualFile = &domain.VirtualFile{
			Path:             p.File.Path,
			Exists:           p.File.Exists,
			ProspectiveLines: lines,
			Content:          p.File.Content,
		}
		return ev, true, nil
	case ProfileShell:
		if strings.TrimSpace(p.Command) == "" {
			return ev, false, nil
		}
		ev.Kind = domain.EventPreCommand
		ev.Command = p.Command
		ev.IsDaemon = p.IsDaemon
		return ev, true, nil
	default:
		return ev, false, nil
	}
}

// RenderPreResponse maps domain.Decision into portable Agent Plugins 1.1.0 stdout JSON.
// force_ask maps to portable "ask"; warn maps to "allow" with a stderr notice.
func RenderPreResponse(d domain.Decision, warnOut io.Writer) PreResponse {
	switch d.Kind {
	case domain.DecisionDeny:
		return PreResponse{Decision: string(domain.DecisionDeny), Reason: d.Reason}
	case domain.DecisionForceAsk:
		return PreResponse{Decision: "ask", Reason: d.Reason}
	case domain.DecisionWarn:
		if warnOut != nil && d.Reason != "" {
			_, _ = fmt.Fprintf(warnOut, "[orchestrAR warning] %s\n", d.Reason)
		}
		return PreResponse{Decision: string(domain.DecisionAllow)}
	default:
		return PreResponse{Decision: string(domain.DecisionAllow)}
	}
}

// ParseStop decodes an Agent Plugins 1.1.0 Stop JSON payload.
func ParseStop(raw []byte) (StopPayload, error) {
	var p StopPayload
	if len(raw) == 0 {
		return p, nil
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("decode agentplugins stop payload: %w", err)
	}
	return p, nil
}

// RenderStopResponse builds a portable StopResponse.
func RenderStopResponse(decision, reason string) StopResponse {
	if decision != "continue" {
		return StopResponse{}
	}
	return StopResponse{Decision: "continue", Reason: reason}
}
