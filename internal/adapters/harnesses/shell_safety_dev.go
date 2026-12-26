package harnesses

import (
	"path/filepath"
	"strings"
)

var safeEphemeralDirs = map[string]bool{
	"node_modules":  true,
	"dist":          true,
	"build":         true,
	".next":         true,
	".nuxt":         true,
	".turbo":        true,
	".cache":        true,
	"coverage":      true,
	".parcel-cache": true,
	"__pycache__":   true,
	".pytest_cache": true,
	".ruff_cache":   true,
}

var npmValueFlags = map[string]bool{
	"--prefix": true, "-C": true, "--cwd": true,
	"--filter": true, "-F": true, "--workspace": true, "-w": true,
}

func isSafeEphemeralRm(rest []string) bool {
	var targets []string
	afterDoubleDash := false
	for _, a := range rest {
		if a == "--" && !afterDoubleDash {
			afterDoubleDash = true
			continue
		}
		if !afterDoubleDash && strings.HasPrefix(a, "-") {
			continue
		}
		targets = append(targets, a)
	}
	if len(targets) == 0 {
		return false
	}
	for _, raw := range targets {
		if !isSingleSafeEphemeralTarget(raw) {
			return false
		}
	}
	return true
}

func isSingleSafeEphemeralTarget(raw string) bool {
	norm := filepath.ToSlash(strings.TrimSpace(raw))
	if norm == "" || norm == "/" || norm == "." || norm == ".." {
		return false
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return false
		}
	}
	// Absolute paths (including /tmp/*) stay denied by policy and deny_patterns.
	if strings.HasPrefix(norm, "/") {
		return false
	}
	// Safe relative build/cache/dependency directories (including trailing / or /*).
	trimmed := strings.TrimSuffix(norm, "/*")
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" || trimmed == "." {
		return false
	}
	base := strings.ToLower(filepath.Base(trimmed))
	return safeEphemeralDirs[base]
}

func isForegroundDevServer(cmdName string, rest, expanded []string) bool {
	switch cmdName {
	case "nodemon":
		return true
	case "flutter":
		return firstPositional(rest) == "run"
	case "flask":
		return firstPositional(rest) == "run"
	case "vite":
		if hasFlag(rest, "--help") || hasFlag(rest, "-h") || hasFlag(rest, "--version") || hasFlag(rest, "-v") {
			return false
		}
		pos := firstPositional(rest)
		return pos == "" || pos == "dev" || pos == "serve" || pos == "preview"
	case "npm", "pnpm", "bun", "yarn":
		script := npmScriptVerb(rest)
		return script == "dev" || script == "start"
	case "docker":
		if hasToken(rest, "compose") && hasToken(rest, "up") {
			return !(hasFlag(expanded, "-d") || hasFlag(rest, "--detach"))
		}
	case "docker-compose":
		if hasToken(rest, "up") {
			return !(hasFlag(expanded, "-d") || hasFlag(rest, "--detach"))
		}
	case "rails":
		return hasToken(rest, "s") || hasToken(rest, "server")
	case "cargo":
		return hasToken(rest, "watch")
	}
	return false
}

func firstPositional(args []string) string {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		return strings.ToLower(a)
	}
	return ""
}

func npmScriptVerb(args []string) string {
	skipNext := false
	for _, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if npmValueFlags[a] {
			skipNext = true
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		low := strings.ToLower(a)
		if low == "run" || low == "run-script" {
			continue
		}
		return low
	}
	return ""
}

func commandSignatureForPatterns(cmdName string, rest []string) string {
	out := []string{cmdName}
	skipInline := false
	for _, a := range rest {
		if skipInline {
			skipInline = false
			continue
		}
		if (cmdName == "node" || cmdName == "python" || cmdName == "python3" || cmdName == "ruby") && (a == "-e" || a == "-c" || a == "--eval") {
			out = append(out, a)
			skipInline = true
			continue
		}
		if cmdName == "git" && (a == "-m" || a == "--message") {
			out = append(out, a)
			skipInline = true
			continue
		}
		if cmdName == "sh" || cmdName == "bash" || cmdName == "zsh" || cmdName == "dash" {
			if a == "-c" {
				out = append(out, a)
				skipInline = true
				continue
			}
		}
		out = append(out, a)
	}
	return strings.Join(out, " ")
}
