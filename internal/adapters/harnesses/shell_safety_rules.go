package harnesses

import (
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"mvdan.cc/sh/v3/syntax"
)

var sensitiveRedirectMarkers = []string{
	".ssh/authorized_keys",
	".ssh/config",
	".ssh/id_",
	"orchestrar.toml",
	".agents/hooks.json",
	"hooks.json",
	"lefthook.yml",
	"/etc/passwd",
	"/etc/shadow",
	"/etc/sudoers",
	"/etc/hosts",
}

var readOnlyCoolifyVerbs = map[string]bool{
	"list": true, "ls": true, "get": true, "show": true,
	"status": true, "logs": true, "log": true, "describe": true,
	"info": true, "version": true, "help": true,
}

var mutatingCoolifyVerbs = map[string]bool{
	"deploy": true, "redeploy": true, "restart": true, "start": true,
	"stop": true, "delete": true, "rm": true, "remove": true,
	"create": true, "update": true, "set": true, "unset": true, "sync": true,
}

var devServerBinaries = map[string]bool{
	"vite": true, "nodemon": true, "flask": true, "flutter": true,
}

func callArgs(call *syntax.CallExpr) []string {
	out := make([]string, 0, len(call.Args))
	for _, w := range call.Args {
		out = append(out, wordText(w))
	}
	return out
}

func wordText(w *syntax.Word) string {
	var b strings.Builder
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			b.WriteString(x.Value)
		case *syntax.SglQuoted:
			b.WriteString(x.Value)
		case *syntax.DblQuoted:
			for _, dp := range x.Parts {
				if l, ok := dp.(*syntax.Lit); ok {
					b.WriteString(l.Value)
				}
			}
		}
	}
	return b.String()
}

func stripCommandWrappers(args []string) []string {
	i := 0
	for i < len(args) {
		base := strings.ToLower(filepath.Base(filepath.ToSlash(args[i])))
		if base == "rtk" {
			i++
			if i < len(args) && strings.ToLower(args[i]) == "proxy" {
				i++
			}
			continue
		}
		if base == "command" || base == "env" {
			i++
			continue
		}
		if strings.Contains(args[i], "=") && !strings.HasPrefix(args[i], "-") {
			i++
			continue
		}
		break
	}
	return args[i:]
}

func expandShortFlags(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && len(a) > 2 {
			for _, ch := range a[1:] {
				out = append(out, "-"+string(ch))
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func collectCallNames(stmt *syntax.Stmt) []string {
	var names []string
	syntax.Walk(stmt, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok {
			args := stripCommandWrappers(callArgs(c))
			if len(args) > 0 {
				names = append(names, strings.ToLower(filepath.Base(filepath.ToSlash(args[0]))))
			}
		}
		return true
	})
	return names
}

func isSelfUnlockCall(cmdName string, rest []string) bool {
	if cmdName != "orchestrar" || len(rest) == 0 {
		return false
	}
	sub := strings.ToLower(rest[0])
	return sub == "unlock" || sub == "mode"
}

func isSensitiveRedirectTarget(target string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(filepath.ToSlash(target)))
	if norm == "" || norm == "/dev/null" {
		return "", false
	}
	for _, marker := range sensitiveRedirectMarkers {
		if strings.Contains(norm, marker) {
			return marker, true
		}
	}
	return "", false
}

func isReadOnlyCoolify(rest []string) bool {
	hasMutating := false
	hasReadOnly := false
	for _, tok := range rest {
		if strings.HasPrefix(tok, "-") {
			continue
		}
		low := strings.ToLower(tok)
		if mutatingCoolifyVerbs[low] {
			hasMutating = true
		}
		if readOnlyCoolifyVerbs[low] {
			hasReadOnly = true
		}
	}
	return hasReadOnly && !hasMutating
}

func evalDangerousCall(cmdName string, rest, expanded []string, joined string, cfg domain.SafetyConfig, isDaemon bool) domain.Decision {
	if cfg.BlockNoVerify && cmdName == "git" {
		if hasFlag(rest, "--no-verify") || (hasToken(rest, "commit") && hasFlag(expanded, "-n")) || strings.Contains(strings.ToLower(joined), "core.hookspath=") {
			return domain.DenyWithRemediation(ShellSafetyRule, "bypassing git hooks (--no-verify, -n, or core.hooksPath) is blocked", "fix the failing hook or check instead of bypassing it")
		}
	}

	if cfg.RequireSudoAskpass && cmdName == "sudo" && !hasFlag(expanded, "-A") {
		return domain.DenyWithRemediation(ShellSafetyRule, "sudo requires -A (askpass) so it does not hang waiting for stdin", "re-run using: sudo -A <command>")
	}

	if cfg.BlockForegroundDevServers && !isDaemon && isForegroundDevServer(cmdName, rest, expanded) {
		return domain.DenyWithRemediation(ShellSafetyRule, "foreground dev server would block the agent loop indefinitely", "set IsDaemon=true on run_command or use detached mode (-d for docker compose up)")
	}

	if cmdName == "rm" && hasFlag(expanded, "-r") && hasFlag(expanded, "-f") {
		return domain.DenyWithRemediation(ShellSafetyRule, "destructive recursive force removal (rm -rf) is blocked", "remove specific files explicitly or ask the user to confirm manual deletion")
	}
	if cmdName == "git" && hasToken(rest, "reset") && hasFlag(rest, "--hard") {
		return domain.DenyWithRemediation(ShellSafetyRule, "destructive git reset --hard is blocked", "use git stash, git restore <file>, or ask the user before discarding work")
	}
	if cmdName == "git" && hasToken(rest, "clean") && hasFlag(expanded, "-f") {
		return domain.DenyWithRemediation(ShellSafetyRule, "destructive git clean -f is blocked", "run git clean -nd to preview untracked files first or ask the user")
	}
	if cmdName == "mkfs" || (cmdName == "dd" && strings.Contains(joined, "of=/dev/")) {
		return domain.DenyWithRemediation(ShellSafetyRule, "low-level disk write command is blocked", "do not modify block devices from agent commands")
	}
	if cmdName == "chmod" && hasFlag(expanded, "-R") && hasToken(rest, "777") && hasToken(rest, "/") {
		return domain.DenyWithRemediation(ShellSafetyRule, "recursive chmod 777 on root path is blocked", "apply minimal scoped permissions to the specific target directory")
	}
	if (cmdName == "python" || cmdName == "python3") && hasToken(rest, "-m") && hasToken(rest, "http.server") {
		return domain.DenyWithRemediation(ShellSafetyRule, "python http.server in foreground is blocked", "use IsDaemon=true or stop the server immediately after verification")
	}
	lowJoined := strings.ToLower(joined)
	if strings.Contains(lowJoined, "drop database") || strings.Contains(lowJoined, "truncate table") || (strings.Contains(lowJoined, "drop schema") && strings.Contains(lowJoined, "cascade")) {
		return domain.DenyWithRemediation(ShellSafetyRule, "destructive SQL DDL statement is blocked", "use reversible migrations or ask the user to approve database destruction")
	}
	return domain.AllowDecision(ShellSafetyRule)
}

func evalForceAskCall(cmdName string, rest, expanded []string, joined string) domain.Decision {
	if cmdName == "git" && hasToken(rest, "push") {
		if (hasFlag(rest, "--force") || hasFlag(expanded, "-f")) && !hasFlag(rest, "--force-with-lease") {
			return domain.ForceAskWithRemediation(ShellSafetyRule, "irreversible force push detected", "prefer --force-with-lease or obtain explicit user confirmation")
		}
		if hasToken(rest, "main") || hasToken(rest, "master") {
			return domain.ForceAskWithRemediation(ShellSafetyRule, "push targeting protected branch (main/master)", "confirm with the user before pushing directly to main/master")
		}
	}
	if cmdName == "gh" && hasToken(rest, "pr") && (hasToken(rest, "merge") || hasToken(rest, "close")) {
		return domain.ForceAskWithRemediation(ShellSafetyRule, "irreversible GitHub PR merge/close action", "confirm PR state with the user before merging or closing")
	}
	if cmdName == "coolify" && !isReadOnlyCoolify(rest) {
		return domain.ForceAskWithRemediation(ShellSafetyRule, "mutating coolify deployment/management action", "confirm target app and environment with the user before running: "+joined)
	}
	if cmdName == "wrangler" && (hasToken(rest, "deploy") || hasToken(rest, "delete")) {
		return domain.ForceAskWithRemediation(ShellSafetyRule, "irreversible Cloudflare wrangler deploy/delete", "confirm target environment with the user before proceeding")
	}
	if cmdName == "prisma" && hasToken(rest, "migrate") {
		return domain.ForceAskWithRemediation(ShellSafetyRule, "database schema migration via prisma migrate", "confirm backup/environment with the user before running migration")
	}
	if cmdName == "rails" && strings.Contains(strings.ToLower(joined), "db:") {
		for _, op := range []string{"db:migrate", "db:rollback", "db:reset", "db:drop", "db:schema:load"} {
			if strings.Contains(strings.ToLower(joined), op) {
				return domain.ForceAskWithRemediation(ShellSafetyRule, "database mutation via rails "+op, "confirm target environment with the user before running "+op)
			}
		}
	}
	return domain.AllowDecision(ShellSafetyRule)
}

func isForegroundDevServer(cmdName string, rest, expanded []string) bool {
	if devServerBinaries[cmdName] {
		return true
	}
	if (cmdName == "npm" || cmdName == "pnpm" || cmdName == "bun" || cmdName == "yarn") && (hasToken(rest, "dev") || hasToken(rest, "start")) {
		return true
	}
	if (cmdName == "docker" && hasToken(rest, "compose") && hasToken(rest, "up")) || (cmdName == "docker-compose" && hasToken(rest, "up")) {
		return !(hasFlag(expanded, "-d") || hasFlag(rest, "--detach"))
	}
	if cmdName == "rails" && (hasToken(rest, "s") || hasToken(rest, "server")) {
		return true
	}
	if cmdName == "cargo" && hasToken(rest, "watch") {
		return true
	}
	return false
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func hasToken(args []string, token string) bool {
	want := strings.ToLower(token)
	for _, a := range args {
		if strings.ToLower(a) == want {
			return true
		}
	}
	return false
}

func containsAny(haystack []string, needles ...string) bool {
	for _, h := range haystack {
		for _, n := range needles {
			if h == n {
				return true
			}
		}
	}
	return false
}
