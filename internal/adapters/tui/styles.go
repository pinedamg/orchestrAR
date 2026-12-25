package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// styles holds lazily constructed Lip Gloss v2 styles so importing this package
// incurs zero init-time cost during hook --pre invocations.
type styles struct {
	title     lipgloss.Style
	subtle    lipgloss.Style
	panel     lipgloss.Style
	pill      lipgloss.Style
	pillOn    lipgloss.Style
	allow     lipgloss.Style
	warn      lipgloss.Style
	ask       lipgloss.Style
	deny      lipgloss.Style
	selected  lipgloss.Style
	active    lipgloss.Style
	guarding  lipgloss.Style
	silent    lipgloss.Style
	degraded  lipgloss.Style
	kpiLabel  lipgloss.Style
	kpiValue  lipgloss.Style
	drawer    lipgloss.Style
	footerBar lipgloss.Style
}

func newStyles() styles {
	borderColor := lipgloss.Color("#334155")
	accent := lipgloss.Color("#38BDF8")
	muted := lipgloss.Color("#94A3B8")
	return styles{
		title:    lipgloss.NewStyle().Bold(true).Foreground(accent),
		subtle:   lipgloss.NewStyle().Foreground(muted),
		panel:    lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderColor).Padding(0, 1),
		pill:     lipgloss.NewStyle().Foreground(muted).Background(lipgloss.Color("#1E293B")).Padding(0, 1),
		pillOn:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#0F172A")).Background(accent).Padding(0, 1),
		allow:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34D399")),
		warn:     lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FBBF24")),
		ask:      lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F59E0B")),
		deny:     lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F87171")),
		selected: lipgloss.NewStyle().Background(lipgloss.Color("#1E293B")).Bold(true),
		active:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34D399")),
		guarding: lipgloss.NewStyle().Foreground(accent),
		silent:   lipgloss.NewStyle().Foreground(muted),
		degraded: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F87171")),
		kpiLabel: lipgloss.NewStyle().Foreground(muted),
		kpiValue: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#E2E8F0")),
		drawer: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(0, 1),
		footerBar: lipgloss.NewStyle().Foreground(muted),
	}
}

func (s styles) decisionBadge(d domain.DecisionKind) string {
	switch d {
	case domain.DecisionDeny:
		return s.deny.Render("DENY     ")
	case domain.DecisionForceAsk:
		return s.ask.Render("FORCE_ASK")
	case domain.DecisionWarn:
		return s.warn.Render("WARN     ")
	default:
		return s.allow.Render("ALLOW    ")
	}
}

func (s styles) statusBadge(status string) string {
	switch status {
	case "ACTIVE":
		return s.active.Render("ACTIVE  ")
	case "GUARDING":
		return s.guarding.Render("GUARDING")
	case "DEGRADED":
		return s.degraded.Render("DEGRADED")
	default:
		return s.silent.Render("SILENT  ")
	}
}

func truncate(text string, max int) string {
	if max <= 0 {
		return ""
	}
	clean := strings.Join(strings.Fields(text), " ")
	r := []rune(clean)
	if len(r) <= max {
		return clean
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}
