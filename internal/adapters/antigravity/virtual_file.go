package antigravity

import (
	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// BuildVirtualFile reconstructs the prospective file contents in memory before a tool writes to disk.
func BuildVirtualFile(toolName string, args map[string]any, cwd string) domain.VirtualFile {
	rawPath := hookio.FirstString(args, "Path", "path", "TargetFile", "targetFile", "target_file", "filePath")
	if rawPath == "" {
		return domain.VirtualFile{}
	}
	existing, exists := hookio.ReadExistingFile(rawPath, cwd)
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
	return hookio.CountLines(content)
}

func applyEdit(toolName string, args map[string]any, existing string) string {
	switch toolName {
	case ToolWriteFile, ToolWriteToFile:
		content := hookio.FirstString(args, "Content", "content", "CodeContent", "codeContent")
		if hookio.FirstBool(args, "Append", "append") {
			return existing + content
		}
		return content
	case ToolEditFile, ToolReplaceFileContent:
		if raw := firstSlice(args, "Edits", "edits"); len(raw) > 0 {
			return applyEditItems(existing, raw)
		}
		return applySingleEdit(existing, args)
	case ToolMultiReplaceFileContent:
		if raw := firstSlice(args, "ReplacementChunks", "replacementChunks", "Edits", "edits"); len(raw) > 0 {
			return applyEditItems(existing, raw)
		}
		return existing
	default:
		return existing
	}
}

func firstSlice(m map[string]any, keys ...string) []any {
	for _, k := range keys {
		if s, ok := m[k].([]any); ok {
			return s
		}
	}
	return nil
}

func applyEditItems(existing string, items []any) string {
	out := existing
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = applySingleEdit(out, m)
		}
	}
	return out
}

func applySingleEdit(existing string, m map[string]any) string {
	target := hookio.FirstString(m, "Target", "target", "TargetContent", "targetContent")
	repl := hookio.FirstString(m, "Replacement", "replacement", "ReplacementContent", "replacementContent")
	replaceAll := hookio.FirstBool(m, "AllowMultiple", "allowMultiple")
	return hookio.ApplyReplace(existing, target, repl, replaceAll)
}
