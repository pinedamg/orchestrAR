package installer

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
)

type selectorStyles struct {
	title    lipgloss.Style
	cursor   lipgloss.Style
	found    lipgloss.Style
	notFound lipgloss.Style
	subtle   lipgloss.Style
	checked  lipgloss.Style
}

func newSelectorStyles() selectorStyles {
	sky := lipgloss.Color(colorArSky)
	sun := lipgloss.Color(colorArSun)
	muted := lipgloss.Color(colorArMuted)
	return selectorStyles{
		title:    lipgloss.NewStyle().Bold(true).Foreground(sky),
		cursor:   lipgloss.NewStyle().Bold(true).Foreground(sun),
		found:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArOK)),
		notFound: lipgloss.NewStyle().Foreground(muted),
		subtle:   lipgloss.NewStyle().Foreground(muted),
		checked:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArWhite)),
	}
}

// SelectorModel is a Bubble Tea v2 multi-select picker for AI coding-agent hosts.
type SelectorModel struct {
	hosts     []hostdetect.HostStatus
	selected  []bool
	cursor    int
	errMsg    string
	confirmed bool
	cancelled bool
	styles    selectorStyles
}

// NewSelectorModel builds a SelectorModel pre-selecting all detected hosts, or
// falling back to hostdetect.HostAntigravity if none were detected.
func NewSelectorModel(hosts []hostdetect.HostStatus) SelectorModel {
	selected := make([]bool, len(hosts))
	anyDetected := false
	for i, h := range hosts {
		if h.Detected {
			selected[i] = true
			anyDetected = true
		}
	}
	if !anyDetected {
		for i, h := range hosts {
			if h.ID == hostdetect.HostAntigravity {
				selected[i] = true
				break
			}
		}
	}
	return SelectorModel{
		hosts:    hosts,
		selected: selected,
		styles:   newSelectorStyles(),
	}
}

// RunHostSelector launches the interactive Bubble Tea v2 host selector.
func RunHostSelector(hosts []hostdetect.HostStatus) ([]hostdetect.HostID, bool, error) {
	finalModel, err := tea.NewProgram(NewSelectorModel(hosts)).Run()
	if err != nil {
		return nil, false, fmt.Errorf("run host selector: %w", err)
	}
	m, ok := finalModel.(SelectorModel)
	if !ok {
		return nil, false, fmt.Errorf("unexpected selector model type %T", finalModel)
	}
	return m.Selected(), m.Cancelled(), nil
}

// Selected returns the currently checked host IDs in list order.
func (m SelectorModel) Selected() []hostdetect.HostID {
	out := make([]hostdetect.HostID, 0, len(m.hosts))
	for i, h := range m.hosts {
		if m.selected[i] {
			out = append(out, h.ID)
		}
	}
	return out
}

// Cancelled reports whether the user aborted selection.
func (m SelectorModel) Cancelled() bool { return m.cancelled }

// Confirmed reports whether the user confirmed selection with Enter.
func (m SelectorModel) Confirmed() bool { return m.confirmed }

// Init implements tea.Model.
func (m SelectorModel) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m SelectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	kp, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch kp.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.hosts)-1 {
			m.cursor++
		}
	case "space", " ":
		if m.cursor >= 0 && m.cursor < len(m.selected) {
			m.selected[m.cursor] = !m.selected[m.cursor]
			m.errMsg = ""
		}
	case "a":
		for i := range m.selected {
			m.selected[i] = true
		}
		m.errMsg = ""
	case "n":
		for i := range m.selected {
			m.selected[i] = false
		}
	case "enter":
		if len(m.Selected()) == 0 {
			m.errMsg = "Seleccioná al menos un host antes de continuar."
			return m, nil
		}
		m.errMsg = ""
		m.confirmed = true
		return m, tea.Quit
	case "q", "esc", "ctrl+c":
		m.cancelled = true
		return m, tea.Quit
	}
	return m, nil
}

// View implements tea.Model.
func (m SelectorModel) View() tea.View {
	return tea.NewView(RenderBanner("", 96) + "\n\n" + m.renderBody())
}

func (m SelectorModel) renderBody() string {
	var b strings.Builder
	b.WriteString(m.styles.title.Render("Seleccioná los hosts de coding-agent a configurar:"))
	b.WriteString("\n\n")

	for i, h := range m.hosts {
		pointer := "  "
		if i == m.cursor {
			pointer = m.styles.cursor.Render("> ")
		}
		box := "[ ]"
		name := h.DisplayName
		if m.selected[i] {
			box = m.styles.checked.Render("[x]")
			name = m.styles.checked.Render(h.DisplayName)
		}
		badge := m.styles.notFound.Render("NOT FOUND")
		if h.Detected {
			badge = m.styles.found.Render("FOUND")
		}
		fmt.Fprintf(&b, "%s%s %s  [%s]\n", pointer, box, name, badge)
		fmt.Fprintf(&b, "      %s\n", m.styles.subtle.Render(h.Reason))
		fmt.Fprintf(&b, "      %s\n", m.styles.subtle.Render("destino: "+h.TargetPath))
	}

	if m.errMsg != "" {
		fmt.Fprintf(&b, "\n  %s\n", lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArDeny)).Render(m.errMsg))
	}
	b.WriteString("\n")
	b.WriteString(m.styles.subtle.Render("↑/↓ mover • space on/off • a todos • n ninguno • enter seguir • q salir"))
	b.WriteString("\n")
	return b.String()
}
