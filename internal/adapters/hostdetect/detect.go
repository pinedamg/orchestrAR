package hostdetect

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var canonicalOrder = []HostID{
	HostAntigravity,
	HostClaude,
	HostCodex,
}

type hostSpec struct {
	id          HostID
	displayName string
	dirRels     []string
	binName     string
	targetRel   string
}

var hostSpecs = []hostSpec{
	{
		id:          HostAntigravity,
		displayName: "Antigravity",
		dirRels: []string{
			filepath.Join(".gemini", "config"),
			filepath.Join(".gemini", "antigravity-cli"),
			filepath.Join(".gemini", "antigravity"),
			filepath.Join(".gemini", "antigravity-ide"),
		},
		binName:   "agy",
		targetRel: filepath.Join(".gemini", "config", "plugins", "orchestrar"),
	},
	{
		id:          HostClaude,
		displayName: "Claude Code",
		dirRels:     []string{".claude"},
		binName:     "claude",
		targetRel:   filepath.Join(".claude", "settings.json"),
	},
	{
		id:          HostCodex,
		displayName: "Codex CLI",
		dirRels:     []string{".codex"},
		binName:     "codex",
		targetRel:   filepath.Join(".codex", "hooks.json"),
	},
}

// Detect inspects env and returns deterministic host statuses in canonical order
// [antigravity, claude, codex].
func Detect(env Env) []HostStatus {
	statFn := env.StatFn
	if statFn == nil {
		statFn = os.Stat
	}

	out := make([]HostStatus, 0, len(hostSpecs))
	for _, spec := range hostSpecs {
		dirPath := firstExistingDir(env.HomeDir, spec.dirRels, statFn)
		binPath := findExecutable(env.PathEnv, spec.binName, statFn)
		dirFound := dirPath != ""
		detected := dirFound || binPath != ""
		targetPath := ""
		if env.HomeDir != "" {
			targetPath = filepath.Join(env.HomeDir, spec.targetRel)
		}

		out = append(out, HostStatus{
			ID:          spec.id,
			DisplayName: spec.displayName,
			Detected:    detected,
			Reason:      formatReason(dirPath, binPath),
			TargetPath:  targetPath,
			DirFound:    dirFound,
			BinPath:     binPath,
		})
	}
	return out
}

// ParseHostSelection parses a comma-separated host list (or "all") into
// deduplicated HostIDs in canonical order [antigravity, claude, codex].
func ParseHostSelection(raw string) ([]HostID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("empty host selection: expected antigravity, claude, codex, or all")
	}

	selected := make(map[HostID]bool, len(canonicalOrder))
	for _, part := range strings.Split(trimmed, ",") {
		tok := strings.ToLower(strings.TrimSpace(part))
		switch tok {
		case "":
			return nil, fmt.Errorf("empty host token in %q", raw)
		case "all":
			for _, id := range canonicalOrder {
				selected[id] = true
			}
		case string(HostAntigravity):
			selected[HostAntigravity] = true
		case string(HostClaude):
			selected[HostClaude] = true
		case string(HostCodex):
			selected[HostCodex] = true
		default:
			return nil, fmt.Errorf("unknown host %q: expected antigravity, claude, codex, or all", tok)
		}
	}

	out := make([]HostID, 0, len(selected))
	for _, id := range canonicalOrder {
		if selected[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func firstExistingDir(home string, rels []string, statFn func(string) (os.FileInfo, error)) string {
	if home == "" {
		return ""
	}
	for _, rel := range rels {
		full := filepath.Join(home, rel)
		info, err := statFn(full)
		if err == nil && info.IsDir() {
			return full
		}
	}
	return ""
}

func findExecutable(pathEnv, name string, statFn func(string) (os.FileInfo, error)) string {
	if pathEnv == "" || name == "" {
		return ""
	}
	candidates := []string{name}
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		candidates = append(candidates, name+".exe")
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		for _, cand := range candidates {
			full := filepath.Join(dir, cand)
			info, err := statFn(full)
			if err != nil || info.IsDir() {
				continue
			}
			if runtime.GOOS == "windows" || info.Mode()&0o111 != 0 {
				return full
			}
		}
	}
	return ""
}

func formatReason(dirPath, binPath string) string {
	switch {
	case dirPath != "" && binPath != "":
		return fmt.Sprintf("found dir %s and binary %s", dirPath, binPath)
	case dirPath != "":
		return fmt.Sprintf("found dir %s", dirPath)
	case binPath != "":
		return fmt.Sprintf("found binary %s", binPath)
	default:
		return "not detected"
	}
}
