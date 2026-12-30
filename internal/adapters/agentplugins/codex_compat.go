package agentplugins

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func parseRawCodexPre(raw []byte, meta hookio.EventMeta, toolName string, toolInput map[string]any, caps *CapabilitiesPayload) (domain.Event, bool, *CapabilitiesPayload, error) {
	switch toolName {
	case "Bash", "shell", "Monitor":
		cmd := hookio.FirstString(toolInput, "command")
		if strings.TrimSpace(cmd) == "" {
			return domain.Event{}, false, caps, nil
		}
		isDaemon := toolName == "Monitor" || hookio.FirstBool(toolInput, "run_in_background", "is_daemon")
		return hookio.NewPreCommandEvent(meta, cmd, isDaemon), true, caps, nil
	case "Write", "Edit", "MultiEdit":
		targetPath := hookio.FirstString(toolInput, "file_path", "path")
		if strings.TrimSpace(targetPath) == "" {
			return domain.Event{}, false, caps, nil
		}
		existing, diskExists := hookio.ReadExistingFile(targetPath, meta.CWD)
		var content string
		switch toolName {
		case "Write":
			content = hookio.FirstString(toolInput, "content")
		case "Edit":
			content = hookio.ApplyReplace(existing, hookio.FirstString(toolInput, "old_string"), hookio.FirstString(toolInput, "new_string"), hookio.FirstBool(toolInput, "replace_all"))
		case "MultiEdit":
			content = applyCodexMultiEdits(existing, toolInput["edits"])
		}
		vf := domain.VirtualFile{
			Path: targetPath, Exists: diskExists,
			ExistingLines: hookio.CountLines(existing), ProspectiveLines: hookio.CountLines(content),
			Content: content,
		}
		return hookio.NewPreWriteEvent(meta, vf), true, caps, nil
	default:
		_ = raw
		return domain.Event{}, false, caps, nil
	}
}

func applyCodexMultiEdits(existing string, rawEdits any) string {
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

func extractCodexToolResponseError(topErr string, raw json.RawMessage) string {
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
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	if msg := hookio.FirstString(m, "error"); strings.TrimSpace(msg) != "" {
		return msg
	}
	for _, key := range []string{"exit_code", "exitCode"} {
		if n, ok := m[key].(float64); ok && int(n) != 0 {
			return fmt.Sprintf("exit_code=%d", int(n))
		}
	}
	if hookio.FirstBool(m, "interrupted") {
		return "interrupted"
	}
	if hookio.FirstBool(m, "is_error", "isError") {
		return "tool_error"
	}
	return ""
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// parsePostToolUsePayload decodes portable or raw Codex PostToolUse payloads.
func (a *Adapter) parsePostToolUsePayload(raw []byte) (domain.Event, bool, error) {
	if len(raw) == 0 {
		return domain.Event{Provider: a.resolveProvider("")}, false, nil
	}
	var p struct {
		ConversationID string          `json:"conversation_id"`
		SessionID      string          `json:"session_id,omitempty"`
		TranscriptPath string          `json:"transcript_path,omitempty"`
		CWD            string          `json:"cwd"`
		ToolProfile    string          `json:"tool_profile"`
		ToolName       string          `json:"tool_name"`
		Command        string          `json:"command"`
		IsDaemon       bool            `json:"is_daemon"`
		Error          string          `json:"error"`
		ToolInput      map[string]any  `json:"tool_input,omitempty"`
		ToolResponse   json.RawMessage `json:"tool_response,omitempty"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.Event{}, false, fmt.Errorf("decode agentplugins post payload: %w", err)
	}
	profile := strings.ToLower(strings.TrimSpace(p.ToolProfile))
	cmd, isDaemon, toolErr := p.Command, p.IsDaemon, p.Error
	if profile == "" && (p.ToolName == "Bash" || p.ToolName == "shell" || p.ToolName == "Monitor") {
		profile = ProfileShell
		cmd = hookio.FirstString(p.ToolInput, "command")
		isDaemon = p.ToolName == "Monitor" || hookio.FirstBool(p.ToolInput, "run_in_background", "is_daemon")
		toolErr = extractCodexToolResponseError(p.Error, p.ToolResponse)
	}
	if profile != ProfileShell || strings.TrimSpace(cmd) == "" {
		return domain.Event{}, false, nil
	}
	meta := hookio.EventMeta{
		CWD:            p.CWD,
		ConversationID: firstNonEmpty(p.ConversationID, p.SessionID),
		Provider:       a.resolveProvider(p.TranscriptPath),
		TranscriptPath: p.TranscriptPath,
		ToolName:       p.ToolName,
	}
	return hookio.NewPostCommandEvent(meta, cmd, isDaemon, toolErr), true, nil
}
