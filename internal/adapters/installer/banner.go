package installer

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// Design guide palette (docs/internal/design-guide.md) — Argentine Flag.
const (
	colorArSky   = "#74ACDF"
	colorArWhite = "#FFFFFF"
	colorArSun   = "#F6B40E"
	colorArNight = "#0B1320"
	colorArMuted = "#9BB2C9"
	colorArOK    = "#4ADE80"
	colorArDeny  = "#F87171"
)

// bannerLines renders "orchestrAR" in crisp block ASCII lettering.
var bannerLines = []string{
	`              _               _             _    ____  `,
	`  ___  _ __ ___| |__   ___  ___| |_ _ __     / \  |  _ \ `,
	` / _ \| '__/ __| '_ \ / _ \/ __| __| '__|   / _ \ | |_) |`,
	`| (_) | | | (__| | | |  __/\__ \ |_| |     / ___ \|  _ < `,
	` \___/|_|  \___|_| |_|\___||___/\__|_|    /_/   \_\_| \_\`,
}

// RenderBanner returns a colorful Argentine-flag striped ASCII banner
// (Celeste #74ACDF -> Blanco #FFFFFF -> Celeste #74ACDF + Sol de Mayo #F6B40E).
// Falls back to a compact single-line badge when width < 62 cols.
func RenderBanner(version string, width int) string {
	ver := strings.TrimSpace(version)
	if ver == "" {
		ver = "v2.0.0"
	}

	if width > 0 && width < 62 {
		sun := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArSun)).Render("☀")
		left := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArSky)).Render("orchestr")
		right := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArWhite)).Render("AR")
		tag := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArSun)).Render(ver)
		sub := lipgloss.NewStyle().Foreground(lipgloss.Color(colorArMuted)).Render("Zero-Token Deterministic Guardrails")
		return sun + " " + left + right + " " + tag + "\n" + sub
	}

	// Horizontal Argentine flag stripes: top 2 Celeste, middle 1 Blanco, bottom 2 Celeste.
	stripeColors := []string{colorArSky, colorArSky, colorArWhite, colorArSky, colorArSky}
	var b strings.Builder
	for i, line := range bannerLines {
		if i > 0 {
			b.WriteByte('\n')
		}
		style := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(stripeColors[i]))
		b.WriteString(style.Render(line))
	}
	b.WriteByte('\n')

	pill := lipgloss.NewStyle().
		Foreground(lipgloss.Color(colorArNight)).
		Background(lipgloss.Color(colorArSun)).
		Bold(true).
		Padding(0, 1).
		Render("☀ " + ver)
	sub := lipgloss.NewStyle().
		Foreground(lipgloss.Color(colorArWhite)).
		Bold(true).
		Render("Zero-Token Deterministic Guardrails")
	meta := lipgloss.NewStyle().
		Foreground(lipgloss.Color(colorArMuted)).
		Render("  ·  <0.5ms p50  ·  Antigravity / Claude / Codex")
	fmt.Fprintf(&b, " %s  %s%s", pill, sub, meta)
	return b.String()
}
