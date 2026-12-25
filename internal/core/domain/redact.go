package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	maxSanitizedCmdLen = 160
	redactedToken      = "[REDACTED]"
)

var (
	reEnvSecret    = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:KEY|TOKEN|SECRET|PASSWORD|PASSWD|PWD|CREDENTIAL|AUTH)[A-Z0-9_]*)=("[^"]*"|'[^']*'|\S+)`)
	reFlagSecretEq = regexp.MustCompile(`(?i)(--?(?:api[-_]?key|token|secret|password|passwd|auth|bearer))=("[^"]*"|'[^']*'|\S+)`)
	reFlagSecretSp = regexp.MustCompile(`(?i)(--?(?:api[-_]?key|token|secret|password|passwd))\s+("[^"]*"|'[^']*'|\S+)`)
	reBearerHeader = regexp.MustCompile(`(?i)(Bearer\s+)[A-Za-z0-9._~+/=-]+`)
	reURLCreds     = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@]+@`)
	reWhitespace   = regexp.MustCompile(`\s+`)
)

// SanitizeCommand redacts secrets/credentials, collapses whitespace, and caps length
// so shell command signatures are safe to persist in telemetry logs.
func SanitizeCommand(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return ""
	}
	s = reURLCreds.ReplaceAllString(s, "${1}"+redactedToken+"@")
	s = reBearerHeader.ReplaceAllString(s, "${1}"+redactedToken)
	s = reEnvSecret.ReplaceAllString(s, "${1}="+redactedToken)
	s = reFlagSecretEq.ReplaceAllString(s, "${1}="+redactedToken)
	s = reFlagSecretSp.ReplaceAllString(s, "${1} "+redactedToken)
	s = reWhitespace.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	if len(s) > maxSanitizedCmdLen {
		s = s[:maxSanitizedCmdLen-3] + "..."
	}
	return s
}

// ShortHash returns the first 12 lowercase hex characters of SHA-256(content),
// or "" when content is empty.
func ShortHash(content string) string {
	if content == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:6])
}

// DeriveRepoFolderTarget normalizes repo, relative folder, and relative target path.
// When repoRoot is empty, cwd is used as the repo fallback to preserve legacy behavior.
func DeriveRepoFolderTarget(repoRoot, cwd, filePath string) (repo, folder, relTarget string) {
	repo = filepath.Clean(strings.TrimSpace(repoRoot))
	if repo == "" || repo == "." {
		if strings.TrimSpace(cwd) != "" {
			repo = filepath.Clean(strings.TrimSpace(cwd))
		} else {
			repo = ""
		}
	}
	cleanRepo := filepath.ToSlash(repo)

	if strings.TrimSpace(filePath) != "" {
		relTarget = normalizeRelative(repo, cwd, filePath)
		dir := filepath.ToSlash(filepath.Dir(relTarget))
		if dir == "" {
			dir = "."
		}
		return cleanRepo, dir, relTarget
	}

	if repo != "" && strings.TrimSpace(cwd) != "" {
		relCWD := normalizeRelative(repo, "", cwd)
		if relCWD == "" || relCWD == "." || strings.HasPrefix(relCWD, "..") {
			return cleanRepo, ".", ""
		}
		return cleanRepo, relCWD, ""
	}
	return cleanRepo, ".", ""
}

func normalizeRelative(repo, cwd, target string) string {
	t := strings.TrimSpace(target)
	if t == "" {
		return ""
	}
	if filepath.IsAbs(t) && repo != "" {
		if rel, err := filepath.Rel(repo, filepath.Clean(t)); err == nil {
			if !strings.HasPrefix(rel, "..") {
				return filepath.ToSlash(filepath.Clean(rel))
			}
		}
		return filepath.ToSlash(filepath.Clean(t))
	}
	if !filepath.IsAbs(t) && cwd != "" && repo != "" && filepath.Clean(cwd) != filepath.Clean(repo) {
		joined := filepath.Join(cwd, t)
		if rel, err := filepath.Rel(repo, joined); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(filepath.Clean(rel))
		}
	}
	return filepath.ToSlash(filepath.Clean(t))
}
