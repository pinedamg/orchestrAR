package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// styles holds lazily constructed Lip Gloss v2 styles so importing this package
// incurs zero init-time cost during hook --pre invocations.
type styles struct {
	title      lipgloss.Style
	subtle     lipgloss.Style
	panel      lipgloss.Style
	pill       lipgloss.Style
	pillOn     lipgloss.Style
	allow      lipgloss.Style
	warn       lipgloss.Style
	ask        lipgloss.Style
	deny       lipgloss.Style
	provAgy    lipgloss.Style
	provClaude lipgloss.Style
	provCodex  lipgloss.Style
	provAP     lipgloss.Style
	selected   lipgloss.Style
	active     lipgloss.Style
	guarding   lipgloss.Style
	silent     lipgloss.Style
	degraded   lipgloss.Style
	kpiLabel   lipgloss.Style
	kpiValue   lipgloss.Style
	drawer     lipgloss.Style
	footerBar  lipgloss.Style
}

func newStyles() styles {
	arSky := lipgloss.Color("#74ACDF")
	arWhite := lipgloss.Color("#FFFFFF")
	arSun := lipgloss.Color("#F6B40E")
	arNight := lipgloss.Color("#0B1320")
	arSurface := lipgloss.Color("#132033")
	arBorder := lipgloss.Color("#263B57")
	arMuted := lipgloss.Color("#9BB2C9")
	ok := lipgloss.Color("#4ADE80")
	deny := lipgloss.Color("#F87171")
	return styles{
		title:      lipgloss.NewStyle().Bold(true).Foreground(arSky),
		subtle:     lipgloss.NewStyle().Foreground(arMuted),
		panel:      lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(arBorder).Padding(0, 1),
		pill:       lipgloss.NewStyle().Foreground(arMuted).Background(arSurface).Padding(0, 1),
		pillOn:     lipgloss.NewStyle().Bold(true).Foreground(arNight).Background(arSky).Padding(0, 1),
		allow:      lipgloss.NewStyle().Bold(true).Foreground(ok),
		warn:       lipgloss.NewStyle().Bold(true).Foreground(arSun),
		ask:        lipgloss.NewStyle().Bold(true).Foreground(arSun),
		deny:       lipgloss.NewStyle().Bold(true).Foreground(deny),
		provAgy:    lipgloss.NewStyle().Bold(true).Foreground(arSky),
		provClaude: lipgloss.NewStyle().Bold(true).Foreground(arSun),
		provCodex:  lipgloss.NewStyle().Bold(true).Foreground(ok),
		provAP:     lipgloss.NewStyle().Bold(true).Foreground(arWhite),
		selected:   lipgloss.NewStyle().Background(arSurface).Foreground(arWhite).Bold(true),
		active:     lipgloss.NewStyle().Bold(true).Foreground(ok),
		guarding:   lipgloss.NewStyle().Foreground(arSky),
		silent:     lipgloss.NewStyle().Foreground(arMuted),
		degraded:   lipgloss.NewStyle().Bold(true).Foreground(deny),
		kpiLabel:   lipgloss.NewStyle().Foreground(arMuted),
		kpiValue:   lipgloss.NewStyle().Bold(true).Foreground(arWhite),
		drawer: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(arSky).
			Padding(0, 1),
		footerBar: lipgloss.NewStyle().Foreground(arMuted),
	}
}

func decisionText(d domain.DecisionKind) string {
	switch d {
	case domain.DecisionDeny:
		return "DENY     "
	case domain.DecisionForceAsk:
		return "FORCE_ASK"
	case domain.DecisionWarn:
		return "WARN     "
	default:
		return "ALLOW    "
	}
}

func (s styles) decisionBadge(d domain.DecisionKind) string {
	switch d {
	case domain.DecisionDeny:
		return s.deny.Render(decisionText(d))
	case domain.DecisionForceAsk:
		return s.ask.Render(decisionText(d))
	case domain.DecisionWarn:
		return s.warn.Render(decisionText(d))
	default:
		return s.allow.Render(decisionText(d))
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

func providerText(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "antigravity":
		return "AGY"
	case "claude":
		return "CLD"
	case "codex":
		return "CDX"
	case "agentplugins":
		return "AP "
	default:
		r := []rune(strings.ToUpper(strings.TrimSpace(provider)))
		if len(r) > 3 {
			r = r[:3]
		}
		p := string(r)
		for len(r) < 3 {
			p += " "
			r = append(r, ' ')
		}
		return p
	}
}

func (s styles) providerBadge(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "antigravity":
		return s.provAgy.Render("AGY")
	case "claude":
		return s.provClaude.Render("CLD")
	case "codex":
		return s.provCodex.Render("CDX")
	case "agentplugins":
		return s.provAP.Render("AP ")
	default:
		return s.subtle.Render(providerText(provider))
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
