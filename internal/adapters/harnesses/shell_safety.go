package harnesses

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const ShellSafetyRule = "shell_safety"

var (
	quotedStringRe = regexp.MustCompile(`'[^']*'|"(\\.|[^"\\])*"`)

	builtinDenyPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\brm\s+-[a-zA-Z]*(?:r[a-zA-Z]*f|f[a-zA-Z]*r)[a-zA-Z]*\b`),
		regexp.MustCompile(`\brm\s+.*(?:--recursive\b.*--force\b|--force\b.*--recursive\b|-[a-zA-Z]*r[a-zA-Z]*\b.*--force\b|--force\b.*-[a-zA-Z]*r[a-zA-Z]*\b|-[a-zA-Z]*r[a-zA-Z]*\s+-[a-zA-Z]*f|-[a-zA-Z]*f[a-zA-Z]*\s+-[a-zA-Z]*r)`),
		regexp.MustCompile(`\bgit\s+reset\s+--hard\b`),
		regexp.MustCompile(`\bgit\s+clean\s+-[a-zA-Z]*f`),
		regexp.MustCompile(`(?i)\b(?:DROP\s+DATABASE|TRUNCATE\s+TABLE|DROP\s+SCHEMA.*CASCADE)\b`),
		regexp.MustCompile(`\b(?:mkfs|dd\s+if=.*of=/dev/)\b`),
		regexp.MustCompile(`\bchmod\s+-[a-zA-Z]*R\s+777\s+/(?:\s|$)`),
		regexp.MustCompile(`\bsleep\s+\d+\s*(?:&&|;|\|)`),
		regexp.MustCompile(`\bpython3?\s+-m\s+http\.server\b`),
	}

	hijackPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\$\(\s*(?:curl|wget|fetch)\b`),
		regexp.MustCompile("(?i)`\\s*(?:curl|wget|fetch)\\b"),
		regexp.MustCompile(`(?i)\|\s*(?:ba|z|da)?sh\b`),
	}

	noVerifyPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bgit\s+(?:commit|push)\b[^;&|]*--no-verify\b`),
		regexp.MustCompile(`\bgit\s+commit\b[^;&|]*\s-[a-zA-Z]*n[a-zA-Z]*(?:\s|$)`),
		regexp.MustCompile(`\bgit\b[^;&|]*-c\s+core\.hooksPath=`),
	}

	devServerRe       = regexp.MustCompile(`(?:^|[;&|]\s*)(?:(?:npx|bunx|yarn|pnpm)\s+)?(?:vite(?:\s+dev)?|next\s+dev|nodemon|cargo\s+watch|flask\s+run|flutter\s+run|rails\s+s(?:erver)?|(?:docker\s+compose|docker-compose)\s+up|(?:npm|pnpm|bun)\s+(?:run\s+)?(?:dev|start)|yarn\s+(?:dev|start))\b`)
	dockerDetachedRe  = regexp.MustCompile(`(?:^|\s)(?:-[a-zA-Z]*d[a-zA-Z]*|--detach)(?:\s|$)`)
	backgroundOpRe    = regexp.MustCompile(`(?:^|[^&])&(?:\s|$)`)
	sudoRe            = regexp.MustCompile(`\bsudo\b`)
	sudoAskpassRe     = regexp.MustCompile(`\bsudo\s+(?:-[a-zA-Z]*A|-A\b)`)
	forcePushRe       = regexp.MustCompile(`\bgit\s+push\b[^;&|]*(?:\s--force\b|\s-f\b)`)
	builtinForceAskRe = []*regexp.Regexp{
		regexp.MustCompile(`\bgit\s+(?:-C\s+\S+\s+)*push\b[^;&|]*\b(?:main|master)\b`),
		regexp.MustCompile(`\bgh\s+pr\s+(?:merge|close)\b`),
		regexp.MustCompile(`\bcoolify\b`),
		regexp.MustCompile(`\bwrangler\s+(?:deploy|delete)\b`),
		regexp.MustCompile(`\bprisma\s+migrate\b`),
		regexp.MustCompile(`\brails\s+db:(?:migrate|rollback|reset|drop|schema:load)\b`),
	}
)

// ShellSafetyHarness enforces deterministic command safety and emits force_ask for irreversible ops.
type ShellSafetyHarness struct {
	cfg            domain.SafetyConfig
	customDeny     []*regexp.Regexp
	customForceAsk []*regexp.Regexp
}

// NewShellSafetyHarness compiles configured patterns and returns a ShellSafetyHarness.
func NewShellSafetyHarness(cfg domain.SafetyConfig) *ShellSafetyHarness {
	return &ShellSafetyHarness{
		cfg:            cfg,
		customDeny:     compilePatterns(cfg.DenyPatterns),
		customForceAsk: compilePatterns(cfg.ForceAskPatterns),
	}
}

func (h *ShellSafetyHarness) Name() string { return ShellSafetyRule }

func (h *ShellSafetyHarness) Supports(kind domain.EventKind) bool {
	return kind == domain.EventPreCommand
}

func (h *ShellSafetyHarness) Evaluate(_ context.Context, ev domain.Event) domain.Decision {
	raw := strings.TrimSpace(ev.Command)
	if raw == "" {
		return domain.AllowDecision(ShellSafetyRule)
	}
	unquoted := stripQuotedStrings(raw)

	if h.cfg.BlockNoVerify {
		for _, re := range noVerifyPatterns {
			if re.MatchString(unquoted) {
				return domain.DenyDecision(ShellSafetyRule, fmt.Sprintf("bypassing git hooks blocked: %s", raw))
			}
		}
	}

	if h.cfg.BlockForegroundDevServers && devServerRe.MatchString(unquoted) {
		isDocker := strings.Contains(unquoted, "docker compose") || strings.Contains(unquoted, "docker-compose")
		detached := isDocker && dockerDetachedRe.MatchString(unquoted)
		if !ev.IsDaemon && !detached && !backgroundOpRe.MatchString(unquoted) {
			return domain.DenyDecision(ShellSafetyRule, fmt.Sprintf("foreground dev server blocked (use IsDaemon=true or -d/&): %s", raw))
		}
	}

	for _, re := range builtinDenyPatterns {
		if re.MatchString(unquoted) {
			return domain.DenyDecision(ShellSafetyRule, fmt.Sprintf("destructive command blocked: %s", raw))
		}
	}
	for _, re := range hijackPatterns {
		if re.MatchString(raw) {
			return domain.DenyDecision(ShellSafetyRule, fmt.Sprintf("remote pipe/subshell hijack blocked: %s", raw))
		}
	}
	for _, re := range h.customDeny {
		if re.MatchString(unquoted) {
			return domain.DenyDecision(ShellSafetyRule, fmt.Sprintf("command matched deny_patterns: %s", raw))
		}
	}

	if h.cfg.RequireSudoAskpass && sudoRe.MatchString(unquoted) && !sudoAskpassRe.MatchString(unquoted) {
		return domain.DenyDecision(ShellSafetyRule, fmt.Sprintf("sudo requires -A (askpass): %s", raw))
	}

	if forcePushRe.MatchString(unquoted) && !strings.Contains(raw, "--force-with-lease") {
		return domain.ForceAskDecision(ShellSafetyRule, fmt.Sprintf("irreversible force push requires approval: %s", raw))
	}
	for _, re := range append(builtinForceAskRe, h.customForceAsk...) {
		if re.MatchString(unquoted) {
			return domain.ForceAskDecision(ShellSafetyRule, fmt.Sprintf("irreversible command requires explicit approval: %s", raw))
		}
	}
	return domain.AllowDecision(ShellSafetyRule)
}

func stripQuotedStrings(cmd string) string {
	return quotedStringRe.ReplaceAllStringFunc(cmd, func(m string) string {
		idx := strings.Index(cmd, m)
		if idx > 0 {
			prefix := strings.TrimSpace(cmd[:idx])
			if strings.HasSuffix(prefix, "-c") || strings.HasSuffix(prefix, "-e") {
				return m
			}
		}
		if len(m) >= 2 {
			return m[:1] + m[len(m)-1:]
		}
		return m
	})
}

func compilePatterns(patterns []string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		if re, err := regexp.Compile(p); err == nil {
			out = append(out, re)
		}
	}
	return out
}
