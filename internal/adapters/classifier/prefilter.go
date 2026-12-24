package classifier

import (
	"path/filepath"
	"strings"
)

// Verdict represents the deterministic Level 0 or sidecar Level 1 decision
// for whether to inject extra semantic rules for the current step.
type Verdict string

const (
	VerdictYes      Verdict = "SI"
	VerdictNo       Verdict = "NO"
	VerdictEvaluate Verdict = "EVALUAR_CON_MODELO"
)

// Input holds the fields available in Antigravity CLI 1.6.2 (no agent_name/profile).
type Input struct {
	FilePath   string `json:"file_path,omitempty"`
	ToolName   string `json:"tool_name,omitempty"`
	PromptText string `json:"prompt_text,omitempty"`
}

var readOnlyTools = map[string]bool{
	"read_file":      true,
	"search_web":     true,
	"list_resources": true,
	"read_resource":  true,
	"find_by_name":   true,
	"grep_search":    true,
	"view_file":      true,
	"list_dir":       true,
	"command_status": true,
}

var nonCodeExts = map[string]bool{
	".svg": true, ".png": true, ".jpg": true, ".jpeg": true, ".webp": true,
	".gif": true, ".ico": true, ".pdf": true, ".csv": true, ".lock": true,
	".sum": true, ".txt": true, ".md": true,
}

var highSignalPaths = []string{
	"/domain/", "/ports/", "/entities/", "/usecases/", "/core/app/",
}

var highSignalKeywords = []string{
	"hexagonal", "clean architecture", "refactor", "domain", "solid",
	"dry", "kiss", "bounded context", "invariant", "migration",
}

// Prefilter executes the sub-millisecond deterministic Level 0 rule filter.
func Prefilter(in Input) (Verdict, string) {
	tool := strings.ToLower(strings.TrimSpace(in.ToolName))
	if readOnlyTools[tool] {
		return VerdictNo, "read-only tool does not require extra design rules"
	}

	normPath := strings.ToLower(filepath.ToSlash(strings.TrimSpace(in.FilePath)))
	if normPath != "" {
		ext := filepath.Ext(normPath)
		if nonCodeExts[ext] {
			return VerdictNo, "non-code asset does not require extra design rules"
		}
		for _, marker := range highSignalPaths {
			if strings.Contains("/"+strings.TrimPrefix(normPath, "./"), marker) {
				return VerdictYes, "path matches architectural core boundary: " + marker
			}
		}
	}

	lowPrompt := strings.ToLower(in.PromptText)
	for _, kw := range highSignalKeywords {
		if strings.Contains(lowPrompt, kw) {
			return VerdictYes, "prompt contains architecture/design keyword: " + kw
		}
	}

	return VerdictEvaluate, "ambiguous code edit; defer to optional sidecar or skip"
}
