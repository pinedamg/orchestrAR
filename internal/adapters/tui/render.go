package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/sessions"
	"github.com/pinedamg/orchestrAR/internal/core/app"
)

func (m Model) renderScreen() string {
	innerW := m.width - 4
	if innerW < 60 {
		innerW = 60
	}

	header := m.renderHeader(innerW)
	liveness := m.renderLiveness(innerW)
	drawer := ""
	drawerLines := 0
	if m.showDetail && len(m.filtered) > 0 {
		drawer = m.renderDetailDrawer(innerW)
		drawerLines = strings.Count(drawer, "\n") + 2
	}
	footer := m.renderFooter()

	fixedLines := strings.Count(header, "\n") + strings.Count(liveness, "\n") + strings.Count(footer, "\n") + drawerLines + 6
	streamRows := m.height - fixedLines
	if streamRows < 4 {
		streamRows = 4
	}
	stream := m.renderStream(innerW, streamRows)

	parts := []string{header, liveness, stream}
	if drawer != "" {
		parts = append(parts, drawer)
	}
	parts = append(parts, footer)
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m Model) renderHeader(innerW int) string {
	repoPill := m.pill("repo", m.filter.Repo, "all")
	provPill := m.pill("provider", m.filter.Provider, "all")
	folderPill := m.pill("folder", m.filter.Folder, "all")
	sesLabel := m.filter.Session
	if sesLabel != "" {
		if resolved := m.snap.SessionNames[sesLabel]; resolved != "" {
			sesLabel = resolved
		} else if !strings.ContainsAny(sesLabel, " \t") && len([]rune(sesLabel)) >= 12 {
			sesLabel = sessions.DisplayName(sesLabel, "")
		}
	}
	sesPill := m.pill("session", sesLabel, "all")
	decPill := m.pill("decision", m.filter.Decision, "all")
	searchVal := m.searchQuery
	if m.searchMode {
		searchVal = m.searchBuf + "_"
	}
	searchPill := m.pill("search", searchVal, "/")

	topLine := fmt.Sprintf("%s  %s  %s  %s  %s  %s  %s",
		m.st.title.Render("orchestrAR watch"),
		repoPill, provPill, folderPill, sesPill, decPill, searchPill)
	if m.filter.Rule != "" {
		topLine += "  " + m.pill("rule", m.filter.Rule, "all")
	}

	interventions := m.efficacy.DenyCount + m.efficacy.ForceAskCount + m.efficacy.WarnCount
	lease := "locked"
	if m.snap.UnlockRemainingS > 0 {
		lease = fmt.Sprintf("unlock:%ds", m.snap.UnlockRemainingS)
	}
	kpiLine := fmt.Sprintf(
		"%s %s  %s %s  %s %s  %s %s  %s %s  %s %s",
		m.st.kpiLabel.Render("Events"), m.st.kpiValue.Render(fmt.Sprintf("%d (%d hits)", m.efficacy.TotalEvents, interventions)),
		m.st.kpiLabel.Render("p50/p95"), m.st.kpiValue.Render(fmt.Sprintf("%.2f/%.2fms", m.efficacy.P50MS, m.efficacy.P95MS)),
		m.st.kpiLabel.Render("P0/P1/P2"), m.st.kpiValue.Render(fmt.Sprintf("%d/%d/%d", m.efficacy.P0SecuritySaves, m.efficacy.P1CorrectnessSaves, m.efficacy.P2HygieneHits)),
		m.st.kpiLabel.Render("Recovery"), m.st.kpiValue.Render(fmt.Sprintf("%.0f%%", m.efficacy.RecoveryRatePct)),
		m.st.kpiLabel.Render("TDD"), m.st.kpiValue.Render(m.snap.TDDStatus),
		m.st.kpiLabel.Render("Policy"), m.st.kpiValue.Render(fmt.Sprintf("%s(%s)", m.snap.PolicyMode, lease)),
	)
	return m.st.panel.Width(innerW + 2).Render(topLine + "\n" + kpiLine)
}

func (m Model) renderLiveness(innerW int) string {
	var b strings.Builder
	b.WriteString(m.st.title.Render("Guardrail Liveness"))
	b.WriteString("  " + m.st.subtle.Render(fmt.Sprintf("(updated %s)", m.snap.UpdatedAt.Format("15:04:05"))))
	maxItems := 6
	if len(m.efficacy.Liveness) < maxItems {
		maxItems = len(m.efficacy.Liveness)
	}
	for i := 0; i < maxItems; i++ {
		h := m.efficacy.Liveness[i]
		b.WriteString(fmt.Sprintf("\n  %-22s %s eval=%-5d hits=%-4d p50=%dus",
			truncate(h.Name, 22), m.st.statusBadge(h.Status), h.Evaluated, h.Hits, h.P50US))
	}
	if len(m.efficacy.Liveness) == 0 {
		b.WriteString("\n  " + m.st.subtle.Render("no guardrails recorded yet"))
	}
	return m.st.panel.Width(innerW + 2).Render(b.String())
}

func (m Model) renderStream(innerW, rows int) string {
	var b strings.Builder
	title := fmt.Sprintf("Live Events (%d matching)", len(m.filtered))
	b.WriteString(m.st.title.Render(title))
	if len(m.filtered) == 0 {
		b.WriteString("\n  " + m.st.subtle.Render("No matching events. Press 'c' to clear filters."))
		return m.st.panel.Width(innerW + 2).Render(b.String())
	}

	start := m.cursor - rows/2
	if start < 0 {
		start = 0
	}
	end := start + rows
	if end > len(m.filtered) {
		end = len(m.filtered)
		start = end - rows
		if start < 0 {
			start = 0
		}
	}

	summaryW := innerW - 56
	if summaryW < 28 {
		summaryW = 28
	}
	locStyle := lipgloss.NewStyle().Width(26).MaxWidth(26)
	for i := start; i < end; i++ {
		e := m.filtered[i]
		ts := e.TS
		if len(ts) >= 19 {
			ts = ts[11:19]
		}
		sesName := sessions.DisplayName(e.ConversationID, e.SessionTitle)
		loc := truncate(fmt.Sprintf("%s·%s", app.RepoLabel(e.Repo), sesName), 26)
		locCell := locStyle.Render(loc)
		sum := truncate(compactStreamSummary(e.Summary, e.Target), summaryW)
		var line string
		if i == m.cursor {
			plain := fmt.Sprintf("> %s %s %s [%s] %s", ts, decisionText(e.Decision), providerText(e.Provider), locCell, sum)
			line = m.st.selected.Render(plain)
		} else {
			line = fmt.Sprintf("  %s %s %s [%s] %s", ts, m.st.decisionBadge(e.Decision), m.st.providerBadge(e.Provider), locCell, sum)
		}
		b.WriteString("\n" + line)
	}
	return m.st.panel.Width(innerW + 2).Render(b.String())
}

func (m Model) renderDetailDrawer(innerW int) string {
	e := m.filtered[m.cursor]
	var b strings.Builder
	b.WriteString(m.st.title.Render("Event Inspector"))
	displayName := sessions.DisplayName(e.ConversationID, e.SessionTitle)
	sesInfo := displayName
	if e.ConversationID != "" && displayName != e.ConversationID {
		sesInfo = fmt.Sprintf("%s (%s)", displayName, e.ConversationID)
	}
	fmt.Fprintf(&b, "\n  Repo/Folder: %s  /  %s   Provider: %s   Step: %d   ToolCall: %s",
		app.RepoLabel(e.Repo), e.Folder, nonEmpty(e.Provider, "-"), e.StepIdx, nonEmpty(e.ToolCallID, "-"))
	fmt.Fprintf(&b, "\n  Session:     %s", nonEmpty(sesInfo, "-"))
	fmt.Fprintf(&b, "\n  Target:      %s", truncate(nonEmpty(e.Target, "-"), innerW-16))
	fmt.Fprintf(&b, "\n  Summary:     %s", truncate(e.Summary, innerW-16))
	if e.Reason != "" {
		fmt.Fprintf(&b, "\n  Reason:      %s", truncate(e.Reason, innerW-16))
	}
	if len(e.Evaluated) > 0 {
		parts := make([]string, 0, len(e.Evaluated))
		for _, ev := range e.Evaluated {
			parts = append(parts, fmt.Sprintf("%s=%s(%dus)", ev.Name, ev.Decision, ev.LatencyUS))
		}
		fmt.Fprintf(&b, "\n  Evaluated:   %s", truncate(strings.Join(parts, "  "), innerW-16))
	}
	return m.st.drawer.Width(innerW + 2).Render(b.String())
}

func (m Model) renderFooter() string {
	return m.st.footerBar.Render("  [r] repo  [p] provider  [f] folder  [s] session  [d] decision  [/] search  [j/k] move  [enter] details  [c] clear  [q] quit")
}

func (m Model) pill(label, val, fallback string) string {
	if val == "" {
		return m.st.pill.Render(label + ":" + fallback)
	}
	return m.st.pillOn.Render(label + ":" + truncate(val, 18))
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// compactStreamSummary replaces a long relative file path with its basename in the
// compact stream row so the decision outcome ("Blocked by ...") stays visible.
func compactStreamSummary(summary, target string) string {
	if target == "" || strings.Contains(target, " ") || !strings.Contains(target, "/") {
		return summary
	}
	idx := strings.LastIndex(target, "/")
	base := target[idx+1:]
	if base == "" {
		return summary
	}
	return strings.Replace(summary, target, base, 1)
}
