package hookio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// CountLines counts text lines consistently (empty string = 0 lines).
func CountLines(content string) int {
	if content == "" {
		return 0
	}
	trimmed := strings.TrimSuffix(content, "\n")
	if trimmed == "" {
		return 1
	}
	return strings.Count(trimmed, "\n") + 1
}

// DetectEnvBypass reports active environment-based governance bypass flags.
func DetectEnvBypass() string {
	for _, key := range []string{"SKIP_TDD_RED_LOCK", "ORCHESTRAR_SKIP_SPEC"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" && val != "0" {
			return key
		}
	}
	return ""
}

// QuoteBinPath double-quotes binPath when it contains whitespace or shell metacharacters.
func QuoteBinPath(binPath string) string {
	if strings.ContainsAny(binPath, " \t\n\r'\";&|$`()") {
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(binPath)
		return `"` + escaped + `"`
	}
	return binPath
}

// IsSensitivePath returns true for secret/credential files that should not be
// read into memory when constructing virtual files.
func IsSensitivePath(p string) bool {
	norm := strings.ToLower(filepath.ToSlash(p))
	base := filepath.Base(norm)
	if strings.HasPrefix(base, ".env") || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.Contains(base, "credentials") {
		return true
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".ssh" || seg == ".aws" || seg == "credentials" {
			return true
		}
	}
	return false
}

// ReadExistingFile resolves rawPath relative to cwd and reads its contents
// unless the target path is classified as sensitive.
func ReadExistingFile(rawPath, cwd string) (content string, exists bool) {
	resolved := rawPath
	if !filepath.IsAbs(resolved) && cwd != "" {
		resolved = filepath.Join(cwd, resolved)
	}
	if IsSensitivePath(resolved) {
		return "", false
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// ApplyReplace applies a string edit to existing content. When target is not
// found in existing, it falls back to appending newline deltas matching the
// line-count difference so line_budget checks remain conservative.
func ApplyReplace(existing, target, repl string, replaceAll bool) string {
	if target != "" && strings.Contains(existing, target) {
		if replaceAll {
			return strings.ReplaceAll(existing, target, repl)
		}
		return strings.Replace(existing, target, repl, 1)
	}
	delta := CountLines(repl) - CountLines(target)
	if delta > 0 {
		return existing + strings.Repeat("\n", delta)
	}
	return existing
}

// NewPreWriteEvent constructs a normalized domain.EventPreWrite from meta and vf.
func NewPreWriteEvent(meta EventMeta, vf domain.VirtualFile) domain.Event {
	return domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Kind:            domain.EventPreWrite,
		Mode:            domain.ModeHook,
		RepoRoot:        config.ResolveRepoRoot(meta.CWD),
		CWD:             meta.CWD,
		ConversationID:  meta.ConversationID,
		SessionTitle:    meta.SessionTitle,
		Provider:        meta.Provider,
		TranscriptPath:  meta.TranscriptPath,
		ArtifactDir:     meta.ArtifactDir,
		StepIdx:         meta.StepIdx,
		ToolCallID:      meta.ToolCallID,
		ModelName:       meta.ModelName,
		ToolName:        meta.ToolName,
		BypassKind:      DetectEnvBypass(),
		VirtualFile:     &vf,
	}
}

// NewPreCommandEvent constructs a normalized domain.EventPreCommand.
func NewPreCommandEvent(meta EventMeta, command string, isDaemon bool) domain.Event {
	return domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Kind:            domain.EventPreCommand,
		Mode:            domain.ModeHook,
		RepoRoot:        config.ResolveRepoRoot(meta.CWD),
		CWD:             meta.CWD,
		ConversationID:  meta.ConversationID,
		SessionTitle:    meta.SessionTitle,
		Provider:        meta.Provider,
		TranscriptPath:  meta.TranscriptPath,
		ArtifactDir:     meta.ArtifactDir,
		StepIdx:         meta.StepIdx,
		ToolCallID:      meta.ToolCallID,
		ModelName:       meta.ModelName,
		ToolName:        meta.ToolName,
		Command:         command,
		IsDaemon:        isDaemon,
		BypassKind:      DetectEnvBypass(),
	}
}

// NewPostCommandEvent constructs a normalized domain.EventPostCommand.
func NewPostCommandEvent(meta EventMeta, command string, isDaemon bool, toolErr string) domain.Event {
	return domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Kind:            domain.EventPostCommand,
		Mode:            domain.ModeHook,
		RepoRoot:        config.ResolveRepoRoot(meta.CWD),
		CWD:             meta.CWD,
		ConversationID:  meta.ConversationID,
		SessionTitle:    meta.SessionTitle,
		Provider:        meta.Provider,
		TranscriptPath:  meta.TranscriptPath,
		ArtifactDir:     meta.ArtifactDir,
		StepIdx:         meta.StepIdx,
		ToolCallID:      meta.ToolCallID,
		ModelName:       meta.ModelName,
		ToolName:        meta.ToolName,
		Command:         command,
		IsDaemon:        isDaemon,
		ToolError:       toolErr,
	}
}

// NewSessionStartEvent constructs a normalized domain.EventSessionStart.
func NewSessionStartEvent(meta EventMeta) domain.Event {
	return domain.Event{
		ProtocolVersion: domain.ProtocolVersion,
		Kind:            domain.EventSessionStart,
		Mode:            domain.ModeHook,
		RepoRoot:        config.ResolveRepoRoot(meta.CWD),
		CWD:             meta.CWD,
		ConversationID:  meta.ConversationID,
		SessionTitle:    meta.SessionTitle,
		Provider:        meta.Provider,
		TranscriptPath:  meta.TranscriptPath,
		ArtifactDir:     meta.ArtifactDir,
		ModelName:       meta.ModelName,
	}
}

// MarshalJSONLine encodes v as a single JSON line terminated by '\n'.
func MarshalJSONLine(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return []byte("{}\n")
	}
	return append(data, '\n')
}

// FirstString returns the first non-empty string value matching keys in m.
func FirstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

// FirstBool returns the first bool value matching keys in m.
func FirstBool(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if b, ok := v.(bool); ok {
				return b
			}
		}
	}
	return false
}
