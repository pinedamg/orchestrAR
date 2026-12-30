package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

// NormalizeEntry upgrades legacy v1 telemetry entries in memory by filling
// derived Folder, HookKind, and human-readable Summary fields.
func NormalizeEntry(e ports.TelemetryEntry) ports.TelemetryEntry {
	if e.Folder == "" {
		if e.HookKind == string(domain.EventPreWrite) || looksLikeFilePath(e.Target) {
			dir := filepath.ToSlash(filepath.Dir(e.Target))
			if dir == "" {
				dir = "."
			}
			e.Folder = dir
		} else {
			e.Folder = "."
		}
	}
	if e.HookKind == "" {
		e.HookKind = inferHookKind(e)
	}
	e.Provider = strings.TrimSpace(e.Provider)
	if e.Provider == "" {
		e.Provider = inferProvider(e)
	}
	e.SessionTitle = strings.TrimSpace(e.SessionTitle)
	if strings.TrimSpace(e.Summary) == "" {
		e.Summary = BuildSummary(e)
	}
	return e
}

func inferProvider(e ports.TelemetryEntry) string {
	switch e.ToolName {
	case "Bash", "Monitor", "Edit", "Write", "MultiEdit":
		return "claude"
	default:
		return "antigravity"
	}
}

// BuildSummary produces a concise, human-readable Action -> Outcome description
// suitable for CLI, TUI, and Web dashboards.
func BuildSummary(e ports.TelemetryEntry) string {
	action := describeAction(e)
	outcome := describeOutcome(e)
	if action == "" {
		return outcome
	}
	return action + " -> " + outcome
}

func describeAction(e ports.TelemetryEntry) string {
	switch e.HookKind {
	case string(domain.EventSessionStart):
		if e.Model != "" {
			return fmt.Sprintf("Session started (model: %s)", e.Model)
		}
		return "Session started"
	case string(domain.EventPreWrite):
		target := e.Target
		if target == "" {
			target = "file"
		}
		verb := "Edited"
		if e.ToolName == "write_file" || e.ToolName == "write_to_file" || e.ToolName == "Write" {
			verb = "Wrote"
		}
		if e.LinesDelta > 0 {
			return fmt.Sprintf("%s %s (+%d lines)", verb, target, e.LinesDelta)
		}
		if e.LinesDelta < 0 {
			return fmt.Sprintf("%s %s (%d lines)", verb, target, e.LinesDelta)
		}
		return fmt.Sprintf("%s %s", verb, target)
	case string(domain.EventPreCommand):
		if e.Target != "" {
			return fmt.Sprintf("Ran command: %s", e.Target)
		}
		return "Ran shell command"
	case string(domain.EventPostCommand):
		if e.Target != "" {
			return fmt.Sprintf("Completed command: %s", e.Target)
		}
		return "Completed shell command"
	case string(domain.EventStop):
		level := e.StopLevel
		if level == "" {
			level = "check"
		}
		if e.StopAttempt > 0 {
			return fmt.Sprintf("Stop gate (%s, attempt %d)", level, e.StopAttempt)
		}
		return fmt.Sprintf("Stop gate (%s)", level)
	case string(domain.EventCLIAudit):
		if e.BypassKind == "unlock_lease" {
			if e.Reason != "" {
				return "Human override: " + e.Reason
			}
			return "Human override: unlocked governance files"
		}
		if strings.HasPrefix(e.BypassKind, "mode_") {
			return fmt.Sprintf("Human override: switched repository mode to %s", strings.TrimPrefix(e.BypassKind, "mode_"))
		}
		if e.Reason != "" {
			return "CLI action: " + e.Reason
		}
		return "CLI governance action"
	case string(domain.EventCheck):
		if e.Target != "" {
			return fmt.Sprintf("CI/backstop check (%s)", e.Target)
		}
		return "CI/backstop check"
	default:
		if e.Target != "" {
			return e.Target
		}
		if e.Rule != "" {
			return fmt.Sprintf("Rule %s evaluated", e.Rule)
		}
		return "Hook event"
	}
}

func describeOutcome(e ports.TelemetryEntry) string {
	switch e.Decision {
	case domain.DecisionDeny:
		rule := nonEmptyOr(e.Rule, "governance")
		if e.Reason != "" {
			return fmt.Sprintf("Blocked by %s (%s)", rule, compactReason(e.Reason))
		}
		return fmt.Sprintf("Blocked by %s", rule)
	case domain.DecisionForceAsk:
		rule := nonEmptyOr(e.Rule, "governance")
		if e.Reason != "" {
			return fmt.Sprintf("Asked confirmation via %s (%s)", rule, compactReason(e.Reason))
		}
		return fmt.Sprintf("Asked confirmation via %s", rule)
	case domain.DecisionWarn:
		rule := nonEmptyOr(e.Rule, "governance")
		if e.Reason != "" {
			return fmt.Sprintf("Warned by %s (%s)", rule, compactReason(e.Reason))
		}
		return fmt.Sprintf("Warned by %s", rule)
	default:
		if e.BypassKind != "" && e.HookKind != string(domain.EventCLIAudit) {
			return fmt.Sprintf("Allowed (bypass: %s)", e.BypassKind)
		}
		if len(e.Evaluated) > 0 {
			names := make([]string, 0, len(e.Evaluated))
			for _, ev := range e.Evaluated {
				if ev.Name != "" {
					names = append(names, ev.Name)
				}
			}
			if len(names) > 0 {
				return fmt.Sprintf("Allowed (checked: %s)", strings.Join(names, ", "))
			}
		}
		if e.Rule != "" {
			return fmt.Sprintf("Allowed (%s)", e.Rule)
		}
		return "Allowed"
	}
}

func inferHookKind(e ports.TelemetryEntry) string {
	switch e.Rule {
	case "shell_safety":
		return string(domain.EventPreCommand)
	case "stop_gate":
		return string(domain.EventStop)
	case "line_budget", "arch_layers", "anti_cheat_guard", "tdd_red_lock", "bdd_spec_gate", "go:gofmt", "python:ruff":
		return string(domain.EventPreWrite)
	default:
		return "hook"
	}
}

func looksLikeFilePath(t string) bool {
	if t == "" || strings.Contains(t, " ") {
		return false
	}
	return strings.Contains(t, "/") || strings.Contains(t, ".")
}

func compactReason(r string) string {
	s := strings.Join(strings.Fields(r), " ")
	runes := []rune(s)
	if len(runes) > 120 {
		return string(runes[:117]) + "..."
	}
	return s
}

func nonEmptyOr(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}
