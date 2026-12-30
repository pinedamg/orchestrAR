// Package claudecode implements hookio.HostAdapter for Claude Code hooks.
//
// Coverage notes:
//   - `@`-referenced files in user prompts do NOT pass through PreToolUse.
//   - Shell commands injected by skills require PreSkillShellCommand.
package claudecode

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	ToolBash      = "Bash"
	ToolMonitor   = "Monitor"
	ToolEdit      = "Edit"
	ToolWrite     = "Write"
	ToolMultiEdit = "MultiEdit"
)

// Adapter translates Claude Code hook stdin/stdout payloads into domain events.
type Adapter struct{}

// NewAdapter constructs the Claude Code HostAdapter.
func NewAdapter() hookio.HostAdapter { return &Adapter{} }

// Name returns the canonical host format name.
func (a *Adapter) Name() string { return "claude" }

type hookPayload struct {
	SessionID      string          `json:"session_id"`
	ConversationID string          `json:"conversation_id"`
	TranscriptPath string          `json:"transcript_path"`
	CWD            string          `json:"cwd"`
	ToolUseID      string          `json:"tool_use_id"`
	ToolName       string          `json:"tool_name"`
	Model          string          `json:"model"`
	Error          string          `json:"error"`
	ToolInput      map[string]any  `json:"tool_input"`
	ToolResponse   json.RawMessage `json:"tool_response"`
}

func (p hookPayload) meta() hookio.EventMeta {
	cid := p.SessionID
	if cid == "" {
		cid = p.ConversationID
	}
	return hookio.EventMeta{
		CWD: p.CWD, ConversationID: cid, Provider: "claude", TranscriptPath: p.TranscriptPath,
		ToolCallID: p.ToolUseID, ModelName: p.Model, ToolName: p.ToolName,
	}
}

type stopPayload struct {
	SessionID      string `json:"session_id"`
	ConversationID string `json:"conversation_id"`
	CWD            string `json:"cwd"`
	StopHookActive bool   `json:"stop_hook_active"`
}

// ParsePreToolUse decodes a Claude Code PreToolUse payload into a domain.Event.
func (a *Adapter) ParsePreToolUse(raw []byte) (domain.Event, bool, error) {
	if len(raw) == 0 {
		return domain.Event{}, false, nil
	}
	var p hookPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, false, fmt.Errorf("decode claude pre payload: %w", err)
	}
	meta := p.meta()
	switch p.ToolName {
	case ToolBash, ToolMonitor:
		cmd := hookio.FirstString(p.ToolInput, "command")
		if strings.TrimSpace(cmd) == "" {
			return domain.Event{}, false, nil
		}
		isDaemon := p.ToolName == ToolMonitor || hookio.FirstBool(p.ToolInput, "run_in_background", "is_daemon")
		return hookio.NewPreCommandEvent(meta, cmd, isDaemon), true, nil
	case ToolWrite, ToolEdit, ToolMultiEdit:
		return parseWriteTool(meta, p.ToolName, p.CWD, p.ToolInput)
	default:
		return domain.Event{}, false, nil
	}
}

func parseWriteTool(meta hookio.EventMeta, tool, cwd string, in map[string]any) (domain.Event, bool, error) {
	targetPath := hookio.FirstString(in, "file_path", "path")
	if strings.TrimSpace(targetPath) == "" {
		return domain.Event{}, false, nil
	}
	existing, exists := hookio.ReadExistingFile(targetPath, cwd)
	var content string
	switch tool {
	case ToolWrite:
		content = hookio.FirstString(in, "content")
	case ToolEdit:
		content = hookio.ApplyReplace(existing, hookio.FirstString(in, "old_string"), hookio.FirstString(in, "new_string"), hookio.FirstBool(in, "replace_all"))
	case ToolMultiEdit:
		content = applyMultiEdits(existing, in["edits"])
	}
	vf := domain.VirtualFile{
		Path: targetPath, Exists: exists, ExistingLines: hookio.CountLines(existing),
		ProspectiveLines: hookio.CountLines(content), Content: content,
	}
	return hookio.NewPreWriteEvent(meta, vf), true, nil
}

func applyMultiEdits(existing string, rawEdits any) string {
	cur := existing
	list, ok := rawEdits.([]any)
	if !ok {
		return cur
	}
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			cur = hookio.ApplyReplace(cur, hookio.FirstString(m, "old_string"), hookio.FirstString(m, "new_string"), hookio.FirstBool(m, "replace_all"))
		}
	}
	return cur
}

// ParsePostToolUse decodes a Claude Code PostToolUse payload for shell tools.
func (a *Adapter) ParsePostToolUse(raw []byte) (domain.Event, bool, error) {
	if len(raw) == 0 {
		return domain.Event{}, false, nil
	}
	var p hookPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, false, fmt.Errorf("decode claude post payload: %w", err)
	}
	if p.ToolName != ToolBash && p.ToolName != ToolMonitor {
		return domain.Event{}, false, nil
	}
	cmd := hookio.FirstString(p.ToolInput, "command")
	if strings.TrimSpace(cmd) == "" {
		return domain.Event{}, false, nil
	}
	isDaemon := p.ToolName == ToolMonitor || hookio.FirstBool(p.ToolInput, "run_in_background", "is_daemon")
	return hookio.NewPostCommandEvent(p.meta(), cmd, isDaemon, extractToolError(p.Error, p.ToolResponse)), true, nil
}

func extractToolError(topErr string, raw json.RawMessage) string {
	if strings.TrimSpace(topErr) != "" {
		return topErr
	}
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if strings.Contains(strings.ToLower(s), "error") {
			return s
		}
		return ""
	}
	var resp map[string]any
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ""
	}
	if msg := hookio.FirstString(resp, "error"); strings.TrimSpace(msg) != "" {
		return msg
	}
	for _, key := range []string{"exit_code", "exitCode"} {
		if n, ok := resp[key].(float64); ok && int(n) != 0 {
			return fmt.Sprintf("exit_code=%d", int(n))
		}
	}
	if hookio.FirstBool(resp, "interrupted") {
		return "interrupted"
	}
	if hookio.FirstBool(resp, "is_error", "isError") {
		return "tool_error"
	}
	return ""
}

// ParseStop decodes a Claude Code Stop payload.
func (a *Adapter) ParseStop(raw []byte) (hookio.StopRequest, error) {
	if len(raw) == 0 {
		return hookio.StopRequest{Provider: "claude"}, nil
	}
	var p stopPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return hookio.StopRequest{}, fmt.Errorf("decode claude stop payload: %w", err)
	}
	cid := p.SessionID
	if cid == "" {
		cid = p.ConversationID
	}
	return hookio.StopRequest{
		ConversationID: cid, CWD: p.CWD, Provider: "claude",
		ContinuationActive: p.StopHookActive, ShortCircuit: p.StopHookActive,
	}, nil
}

// ParseSessionStart decodes a Claude Code SessionStart payload.
func (a *Adapter) ParseSessionStart(raw []byte) (domain.Event, error) {
	if len(raw) == 0 {
		return hookio.NewSessionStartEvent(hookio.EventMeta{Provider: "claude"}), nil
	}
	var p hookPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, fmt.Errorf("decode claude session_start payload: %w", err)
	}
	return hookio.NewSessionStartEvent(p.meta()), nil
}

// RenderPreDecision formats a governance decision for Claude Code.
// CRITICAL: Exit code 1 is never returned (Claude Code treats exit 1 as non-blocking).
func (a *Adapter) RenderPreDecision(d domain.Decision) hookio.HookOutput {
	switch d.Kind {
	case domain.DecisionWarn:
		return hookio.HookOutput{ExitCode: 0, Stderr: "[orchestrAR warning] " + d.Reason + "\n"}
	case domain.DecisionForceAsk:
		payload := map[string]any{
			"hookSpecificOutput": map[string]string{
				"hookEventName":            "PreToolUse",
				"permissionDecision":       "ask",
				"permissionDecisionReason": ensureRemediation(d.Rule, d.Reason),
			},
		}
		return hookio.HookOutput{ExitCode: 0, Stdout: hookio.MarshalJSONLine(payload)}
	case domain.DecisionDeny:
		return hookio.HookOutput{ExitCode: 2, Stderr: ensureRemediation(d.Rule, d.Reason) + "\n"}
	default:
		return hookio.HookOutput{ExitCode: 0}
	}
}

func ensureRemediation(rule, reason string) string {
	if strings.HasPrefix(strings.TrimSpace(reason), "[") {
		return reason
	}
	return domain.FormatRemediation(rule, reason, "")
}

// RenderPrePanic emits a fail-closed exit-2 response on hook panic.
func (a *Adapter) RenderPrePanic(r any) hookio.HookOutput {
	d := domain.DenyWithRemediation(
		"orchestrar_hook",
		fmt.Sprintf("internal hook panic: %v", r),
		"check orchestrar health and inspect the command/payload before retrying",
	)
	return hookio.HookOutput{ExitCode: 2, Stderr: d.Reason + "\n"}
}

// RenderPostOutput returns a neutral exit-0 response for PostToolUse.
func (a *Adapter) RenderPostOutput() hookio.HookOutput { return hookio.HookOutput{ExitCode: 0} }

// RenderStopResult maps stopgate output to Claude Code exit codes.
func (a *Adapter) RenderStopResult(res hookio.StopResult) hookio.HookOutput {
	if res.Decision == "continue" {
		return hookio.HookOutput{ExitCode: 2, Stderr: res.Reason + "\n"}
	}
	return hookio.HookOutput{ExitCode: 0}
}

// RenderSessionBanner emits a SessionStart systemMessage banner.
func (a *Adapter) RenderSessionBanner(markdown string) hookio.HookOutput {
	if markdown == "" {
		return hookio.HookOutput{ExitCode: 0}
	}
	return hookio.HookOutput{ExitCode: 0, Stdout: hookio.MarshalJSONLine(map[string]string{"systemMessage": markdown})}
}
