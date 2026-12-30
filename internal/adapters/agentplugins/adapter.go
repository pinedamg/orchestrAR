package agentplugins

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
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

// CapabilitiesPayload advertises optional host capabilities in PreToolUse payloads.
type CapabilitiesPayload struct {
	SupportsAsk *bool `json:"supports_ask,omitempty"`
}

// PreToolUsePayload mirrors the portable Agent Plugins 1.1.0 PreToolUse contract.
type PreToolUsePayload struct {
	ConversationID string               `json:"conversation_id"`
	SessionID      string               `json:"session_id,omitempty"`
	TranscriptPath string               `json:"transcript_path,omitempty"`
	CWD            string               `json:"cwd"`
	ToolProfile    string               `json:"tool_profile"`
	ToolName       string               `json:"tool_name"`
	Command        string               `json:"command"`
	IsDaemon       bool                 `json:"is_daemon"`
	File           FilePayload          `json:"file"`
	ToolInput      map[string]any       `json:"tool_input,omitempty"`
	Capabilities   *CapabilitiesPayload `json:"capabilities,omitempty"`
}

// PreResponse is the portable Agent Plugins 1.1.0 PreToolUse stdout decision.
type PreResponse struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

// StopPayload mirrors the portable Agent Plugins 1.1.0 Stop contract.
type StopPayload struct {
	ConversationID     string `json:"conversation_id"`
	SessionID          string `json:"session_id,omitempty"`
	TranscriptPath     string `json:"transcript_path,omitempty"`
	CWD                string `json:"cwd"`
	TerminationReason  string `json:"termination_reason"`
	ContinuationActive bool   `json:"continuation_active"`
	StopHookActive     bool   `json:"stop_hook_active,omitempty"`
}

// StopResponse mirrors the portable Agent Plugins 1.1.0 Stop stdout contract.
type StopResponse struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// Adapter implements hookio.HostAdapter for portable Agent Plugins 1.1.0 hosts.
type Adapter struct {
	nativeAsk       bool
	provider        string
	lastSupportsAsk *bool
}

// Option configures an Agent Plugins Adapter.
type Option func(*Adapter)

// WithNativeAsk controls whether the host natively supports "ask" decisions.
func WithNativeAsk(v bool) Option { return func(a *Adapter) { a.nativeAsk = v } }

// WithProvider sets an explicit telemetry provider label (e.g. "codex").
func WithProvider(p string) Option { return func(a *Adapter) { a.provider = strings.TrimSpace(p) } }

// NewAdapter constructs an Agent Plugins 1.1.0 HostAdapter (nativeAsk defaults to true).
func NewAdapter(opts ...Option) hookio.HostAdapter {
	a := &Adapter{nativeAsk: true}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

// Name returns the canonical host format name.
func (a *Adapter) Name() string {
	if a.provider != "" {
		return a.provider
	}
	return "agentplugins"
}

func (a *Adapter) resolveProvider(transcriptPath string) string {
	if a.provider != "" {
		return a.provider
	}
	norm := filepath.ToSlash(transcriptPath)
	if os.Getenv("CODEX_HOME") != "" || os.Getenv("CODEX_THREAD_ID") != "" || os.Getenv("CODEX_SESSION_ID") != "" || strings.Contains(norm, "/.codex/") {
		return "codex"
	}
	return "agentplugins"
}

func (a *Adapter) supportsAsk() bool {
	return a.nativeAsk && (a.lastSupportsAsk == nil || *a.lastSupportsAsk)
}

// ParsePreToolUse converts an Agent Plugins 1.1.0 PreToolUse JSON payload into a domain.Event.
func ParsePreToolUse(raw []byte) (domain.Event, bool, error) {
	ev, ok, _, err := parsePreToolUse(raw, "agentplugins")
	return ev, ok, err
}

func parsePreToolUse(raw []byte, provider string) (domain.Event, bool, *CapabilitiesPayload, error) {
	if len(raw) == 0 {
		return domain.Event{}, false, nil, nil
	}
	var p PreToolUsePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, false, nil, fmt.Errorf("decode agentplugins payload: %w", err)
	}
	meta := hookio.EventMeta{CWD: p.CWD, ConversationID: firstNonEmpty(p.ConversationID, p.SessionID), Provider: provider, TranscriptPath: p.TranscriptPath, ToolName: p.ToolName}
	profile := strings.ToLower(strings.TrimSpace(p.ToolProfile))
	if profile == "" && p.ToolName != "" {
		return parseRawCodexPre(raw, meta, p.ToolName, p.ToolInput, p.Capabilities)
	}
	switch profile {
	case ProfileFileModify:
		if strings.TrimSpace(p.File.Path) == "" {
			return domain.Event{}, false, p.Capabilities, nil
		}
		existing, diskExists := hookio.ReadExistingFile(p.File.Path, p.CWD)
		vf := domain.VirtualFile{
			Path: p.File.Path, Exists: p.File.Exists || diskExists,
			ExistingLines: hookio.CountLines(existing), ProspectiveLines: hookio.CountLines(p.File.Content),
			Content: p.File.Content,
		}
		return hookio.NewPreWriteEvent(meta, vf), true, p.Capabilities, nil
	case ProfileShell:
		if strings.TrimSpace(p.Command) == "" {
			return domain.Event{}, false, p.Capabilities, nil
		}
		return hookio.NewPreCommandEvent(meta, p.Command, p.IsDaemon), true, p.Capabilities, nil
	default:
		return domain.Event{}, false, p.Capabilities, nil
	}
}

// ParsePreToolUse implements hookio.HostAdapter.
func (a *Adapter) ParsePreToolUse(raw []byte) (domain.Event, bool, error) {
	a.lastSupportsAsk = nil
	ev, ok, caps, err := parsePreToolUse(raw, a.resolveProvider(""))
	if caps != nil {
		a.lastSupportsAsk = caps.SupportsAsk
	}
	if ok && ev.Provider == "agentplugins" {
		ev.Provider = a.resolveProvider(ev.TranscriptPath)
	}
	return ev, ok, err
}

// ParsePostToolUse decodes a portable PostToolUse payload for shell tools.
func (a *Adapter) ParsePostToolUse(raw []byte) (domain.Event, bool, error) {
	return a.parsePostToolUsePayload(raw)
}

// ParseSessionStart decodes a portable SessionStart payload.
func (a *Adapter) ParseSessionStart(raw []byte) (domain.Event, error) {
	if len(raw) == 0 {
		return hookio.NewSessionStartEvent(hookio.EventMeta{Provider: a.resolveProvider("")}), nil
	}
	var p struct {
		ConversationID string `json:"conversation_id"`
		SessionID      string `json:"session_id,omitempty"`
		TranscriptPath string `json:"transcript_path,omitempty"`
		CWD            string `json:"cwd"`
		Model          string `json:"model"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, fmt.Errorf("decode agentplugins session_start payload: %w", err)
	}
	return hookio.NewSessionStartEvent(hookio.EventMeta{
		CWD: p.CWD, ConversationID: firstNonEmpty(p.ConversationID, p.SessionID),
		Provider: a.resolveProvider(p.TranscriptPath), TranscriptPath: p.TranscriptPath, ModelName: p.Model,
	}), nil
}

// RenderPreResponse maps domain.Decision into portable Agent Plugins 1.1.0 stdout JSON.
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

// RenderPreDecision renders a decision as portable JSON, degrading force_ask to deny
// when the host does not natively support interactive "ask".
func (a *Adapter) RenderPreDecision(d domain.Decision) hookio.HookOutput {
	if d.Kind == domain.DecisionForceAsk && !a.supportsAsk() {
		reason := d.Reason
		if !strings.HasPrefix(strings.TrimSpace(reason), "[") {
			reason = domain.FormatRemediation(d.Rule, reason, "host does not support native ask; obtain explicit manual user confirmation before retrying")
		}
		return hookio.HookOutput{ExitCode: 0, Stdout: hookio.MarshalJSONLine(PreResponse{Decision: string(domain.DecisionDeny), Reason: reason})}
	}
	var stderr strings.Builder
	resp := RenderPreResponse(d, &stderr)
	return hookio.HookOutput{ExitCode: 0, Stdout: hookio.MarshalJSONLine(resp), Stderr: stderr.String()}
}

// RenderPrePanic emits a fail-closed exit-0 JSON deny on hook panic.
func (a *Adapter) RenderPrePanic(r any) hookio.HookOutput {
	d := domain.DenyWithRemediation("orchestrar_hook", fmt.Sprintf("internal hook panic: %v", r), "check orchestrar health and inspect the command/payload before retrying")
	return hookio.HookOutput{
		ExitCode: 0,
		Stdout:   hookio.MarshalJSONLine(PreResponse{Decision: string(domain.DecisionDeny), Reason: d.Reason}),
		Stderr:   fmt.Sprintf("[orchestrAR] recovered panic: %v\n", r),
	}
}

// RenderPostOutput returns a neutral exit-0 response for PostToolUse.
func (a *Adapter) RenderPostOutput() hookio.HookOutput { return hookio.HookOutput{ExitCode: 0} }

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

// ParseStop implements hookio.HostAdapter with ShortCircuit on continuation_active.
func (a *Adapter) ParseStop(raw []byte) (hookio.StopRequest, error) {
	p, err := ParseStop(raw)
	if err != nil {
		return hookio.StopRequest{}, err
	}
	cont := p.ContinuationActive || p.StopHookActive
	return hookio.StopRequest{
		ConversationID: firstNonEmpty(p.ConversationID, p.SessionID), CWD: p.CWD,
		Provider: a.resolveProvider(p.TranscriptPath), TerminationReason: p.TerminationReason,
		ContinuationActive: cont, ShortCircuit: cont,
	}, nil
}

// RenderStopResponse builds a portable StopResponse.
func RenderStopResponse(decision, reason string) StopResponse {
	if decision != "continue" {
		return StopResponse{}
	}
	return StopResponse{Decision: "continue", Reason: reason}
}

// RenderStopResult encodes a StopResult as portable JSON.
func (a *Adapter) RenderStopResult(res hookio.StopResult) hookio.HookOutput {
	return hookio.HookOutput{ExitCode: 0, Stdout: hookio.MarshalJSONLine(RenderStopResponse(res.Decision, res.Reason))}
}

// RenderSessionBanner emits a portable SessionStart systemMessage JSON line.
func (a *Adapter) RenderSessionBanner(markdown string) hookio.HookOutput {
	if markdown == "" {
		return hookio.HookOutput{ExitCode: 0}
	}
	return hookio.HookOutput{ExitCode: 0, Stdout: hookio.MarshalJSONLine(map[string]string{"systemMessage": markdown})}
}
