package harnesses

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"mvdan.cc/sh/v3/syntax"
)

const ShellSafetyRule = "shell_safety"

var quotedStringRe = regexp.MustCompile(`'[^']*'|"(\\.|[^"\\])*"`)

// ShellSafetyHarness enforces AST-based command safety using mvdan.cc/sh/v3
// with fail-closed semantics on parse errors and native force_ask for irreversible ops.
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

	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	prog, err := parser.Parse(strings.NewReader(raw), "command")
	if err != nil {
		return domain.DenyWithRemediation(
			ShellSafetyRule,
			fmt.Sprintf("failed to parse shell command AST: %v", err),
			"fix the shell syntax (balanced quotes, valid operators) and re-run the command",
		)
	}

	var results []domain.Decision
	syntax.Walk(prog, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.BinaryCmd:
			if n.Op == syntax.Pipe {
				if d := evalPipeToShell(n); d.Kind != domain.DecisionAllow {
					results = append(results, d)
				}
			}
		case *syntax.Redirect:
			if d := evalRedirect(n); d.Kind != domain.DecisionAllow {
				results = append(results, d)
			}
		case *syntax.CallExpr:
			if d := h.evalCallExpr(n, raw, ev.IsDaemon); d.Kind != domain.DecisionAllow {
				results = append(results, d)
			}
		}
		return true
	})

	return domain.MergeDecisions(results)
}

func (h *ShellSafetyHarness) evalCallExpr(call *syntax.CallExpr, raw string, isDaemon bool) domain.Decision {
	args := callArgs(call)
	if len(args) == 0 {
		return domain.AllowDecision(ShellSafetyRule)
	}

	// Skip env-wrapper tokens (env, command, rtk, rtk proxy).
	args = stripCommandWrappers(args)
	if len(args) == 0 {
		return domain.AllowDecision(ShellSafetyRule)
	}

	cmdName := strings.ToLower(filepath.Base(filepath.ToSlash(args[0])))
	rest := args[1:]
	expanded := expandShortFlags(rest)
	joined := strings.Join(append([]string{cmdName}, rest...), " ")

	if isSelfUnlockCall(cmdName, rest) {
		return domain.DenyWithRemediation(
			ShellSafetyRule,
			"agents are not permitted to run orchestrar unlock or orchestrar mode",
			"stop and ask the user to run the command manually in their terminal (e.g., orchestrar unlock --ttl 15m or orchestrar mode normal)",
		)
	}

	if d := evalDangerousCall(cmdName, rest, expanded, joined, h.cfg, isDaemon); d.Kind != domain.DecisionAllow {
		return d
	}

	for _, re := range h.customDeny {
		if re.MatchString(joined) || re.MatchString(stripQuotedStrings(raw)) {
			return domain.DenyWithRemediation(
				ShellSafetyRule,
				fmt.Sprintf("command matched configured deny_patterns: %s", joined),
				"use a safe alternative command or review [safety].deny_patterns in orchestrar.toml with the user",
			)
		}
	}

	// Differentiate read-only coolify inspection from mutating coolify actions
	// even when legacy orchestrar.toml includes broad "coolify" in force_ask_patterns.
	if cmdName == "coolify" && isReadOnlyCoolify(rest) {
		return domain.AllowDecision(ShellSafetyRule)
	}

	if d := evalForceAskCall(cmdName, rest, expanded, joined); d.Kind != domain.DecisionAllow {
		return d
	}

	for _, re := range h.customForceAsk {
		if cmdName == "coolify" && re.String() == "coolify" {
			continue
		}
		if re.MatchString(joined) {
			return domain.ForceAskWithRemediation(
				ShellSafetyRule,
				fmt.Sprintf("command matched configured force_ask_patterns: %s", joined),
				"confirm the irreversible operation explicitly with the user before executing",
			)
		}
	}
	return domain.AllowDecision(ShellSafetyRule)
}

func evalPipeToShell(bin *syntax.BinaryCmd) domain.Decision {
	rightCalls := collectCallNames(bin.Y)
	if !containsAny(rightCalls, "sh", "bash", "zsh", "dash") {
		return domain.AllowDecision(ShellSafetyRule)
	}
	leftCalls := collectCallNames(bin.X)
	if containsAny(leftCalls, "curl", "wget", "fetch") {
		return domain.DenyWithRemediation(
			ShellSafetyRule,
			"remote download piped directly into a shell interpreter is blocked",
			"download the script to a temporary file, inspect it first, then run it explicitly",
		)
	}
	return domain.AllowDecision(ShellSafetyRule)
}

func evalRedirect(r *syntax.Redirect) domain.Decision {
	if r.Word == nil {
		return domain.AllowDecision(ShellSafetyRule)
	}
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.RdrInOut:
	default:
		return domain.AllowDecision(ShellSafetyRule)
	}
	target := wordText(r.Word)
	if matched, bad := isSensitiveRedirectTarget(target); bad {
		return domain.DenyWithRemediation(
			ShellSafetyRule,
			fmt.Sprintf("shell redirection writes to sensitive path %q (matched %q)", target, matched),
			"edit non-sensitive files with write_file/edit_file or ask the user to update protected files manually",
		)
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
