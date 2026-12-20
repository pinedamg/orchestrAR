package antigravity

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// BuildVirtualFile reconstructs the prospective file contents in memory before a tool writes to disk.
func BuildVirtualFile(toolName string, args map[string]any, cwd string) domain.VirtualFile {
	rawPath := firstString(args, "Path", "path", "TargetFile", "targetFile", "target_file", "filePath")
	if rawPath == "" {
		return domain.VirtualFile{}
	}

	resolved := rawPath
	if !filepath.IsAbs(resolved) && cwd != "" {
		resolved = filepath.Join(cwd, resolved)
	}

	existing := ""
	exists := false
	if !isSensitivePath(resolved) {
		if data, err := os.ReadFile(resolved); err == nil {
			existing = string(data)
			exists = true
		}
	}

	prospective := applyEdit(toolName, args, existing)
	return domain.VirtualFile{
		Path:             rawPath,
		Exists:           exists,
		ExistingLines:    CountLines(existing),
		ProspectiveLines: CountLines(prospective),
		Content:          prospective,
	}
}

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

func applyEdit(toolName string, args map[string]any, existing string) string {
	switch toolName {
	case ToolWriteFile, ToolWriteToFile:
		content := firstString(args, "Content", "content", "CodeContent", "codeContent")
		if firstBool(args, "Append", "append") {
			if existing == "" {
				return content
			}
			return existing + content
		}
		return content
	case ToolEditFile, ToolReplaceFileContent:
		if edits, ok := args["Edits"].([]any); ok && len(edits) > 0 {
			out := existing
			for _, item := range edits {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				target := firstString(m, "Target", "target", "TargetContent", "targetContent")
				repl := firstString(m, "Replacement", "replacement", "ReplacementContent", "replacementContent")
				if target != "" {
					out = strings.ReplaceAll(out, target, repl)
				}
			}
			return out
		}
		target := firstString(args, "Target", "target", "TargetContent", "targetContent")
		repl := firstString(args, "Replacement", "replacement", "ReplacementContent", "replacementContent")
		if target != "" && strings.Contains(existing, target) {
			return strings.ReplaceAll(existing, target, repl)
		}
		delta := CountLines(repl) - CountLines(target)
		if delta > 0 {
			return existing + strings.Repeat("\n", delta)
		}
		return existing
	default:
		return existing
	}
}

func isSensitivePath(p string) bool {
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

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

func firstBool(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if b, ok := v.(bool); ok {
				return b
			}
		}
	}
	return false
}
