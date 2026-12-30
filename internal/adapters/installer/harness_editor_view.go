package installer

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m HarnessConfigModel) View() tea.View { return tea.NewView(m.RenderBody()) }

// RenderBody renders the harness list or active field editor without outer banner.
func (m HarnessConfigModel) RenderBody() string {
	if m.inEditor {
		return m.renderEditorView()
	}
	var b strings.Builder
	b.WriteString(m.styles.title.Render("Harnesses y reglas"))
	b.WriteString("  " + m.renderProfileStrip() + "\n")
	scope := m.scopeLabel
	if scope == "" {
		scope = "settings GLOBALES (~/.config/orchestrar/orchestrar.toml) — sobreescribible por repo/folder con orchestrar.toml local."
	}
	b.WriteString(m.styles.subtle.Render("Alcance: "+scope) + "\n\n")

	for i, s := range m.specs {
		ptr := "  "
		if i == m.cursor {
			ptr = m.styles.cursor.Render("❯ ")
		}
		box, paddedName := "[ ]", fmt.Sprintf("%-22s", s.Name)
		if s.IsEnabled(m.cfg) {
			box = m.styles.found.Render("[x]")
			paddedName = m.styles.checked.Render(paddedName)
		}
		fmt.Fprintf(&b, "%s%s %s %s %s\n", ptr, box, tierBadge(s.Tier), paddedName, m.styles.subtle.Render(s.Summary(m.cfg)))
	}

	sel := m.specs[m.cursor]
	card := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(colorArSky)).Padding(0, 1).Render(
		fmt.Sprintf("%s %s\n%s",
			m.styles.checked.Render(sel.Name),
			m.styles.subtle.Render("("+sel.ID+")"),
			lipgloss.NewStyle().Foreground(lipgloss.Color(colorArWhite)).Render(sel.Description),
		),
	)
	b.WriteString("\n" + card + "\n\n")
	hint := "↑/↓ mover • space on/off • e editar • g paso a paso (1..8) • 1..5 perfil • enter seguir"
	if m.embedded {
		hint += " • b atrás"
	}
	b.WriteString(m.styles.subtle.Render(hint+" • q salir") + "\n")
	return b.String()
}

func (m HarnessConfigModel) renderEditorView() string {
	var b strings.Builder
	spec := m.specs[m.cursor]
	title := spec.Name
	if m.walkthrough {
		title = fmt.Sprintf("Paso %d/%d — %s", m.cursor+1, len(m.specs), spec.Name)
	}
	fmt.Fprintf(&b, "%s  %s  %s\n", m.styles.title.Render(title), tierBadge(spec.Tier), m.styles.subtle.Render("("+spec.ID+")"))
	b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(colorArWhite)).Render(spec.Description) + "\n\n")

	for i, f := range spec.Fields {
		ptr := "  "
		if i == m.fieldCursor {
			ptr = m.styles.cursor.Render("❯ ")
		}
		val := f.Get(&m.cfg)
		if m.editingField && i == m.fieldCursor {
			val = m.styles.checked.Render(m.editBuf + "▏")
		} else if f.Kind == "bool" {
			if val == "true" {
				val = m.styles.found.Render("ON")
			} else {
				val = m.styles.notFound.Render("OFF")
			}
		} else if f.Kind == "enum" {
			val = m.styles.cursor.Render(val) + m.styles.subtle.Render(" ("+strings.Join(f.Options, "|")+")")
		} else if val == "" {
			val = m.styles.subtle.Render("(vacío)")
		} else {
			val = m.styles.checked.Render(val)
		}
		fmt.Fprintf(&b, "%s%-28s %s\n", ptr, f.Label, val)
		if i == m.fieldCursor && f.Help != "" {
			fmt.Fprintf(&b, "    %s\n", m.styles.subtle.Render("↳ "+f.Help))
		}
	}
	if m.editErr != "" {
		fmt.Fprintf(&b, "\n  %s\n", lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArDeny)).Render("error: "+m.editErr))
	}
	b.WriteString("\n")
	switch {
	case m.editingField:
		b.WriteString(m.styles.subtle.Render("escribí valor • enter guardar • esc cancelar"))
	case m.walkthrough:
		b.WriteString(m.styles.subtle.Render("↑/↓ campo • space/enter editar • p anterior • n siguiente • esc volver a lista"))
	default:
		b.WriteString(m.styles.subtle.Render("↑/↓ campo • space/enter editar o toggle • esc/b volver"))
	}
	return b.String() + "\n"
}

func (m HarnessConfigModel) renderProfileStrip() string {
	items := []struct{ key, id string }{{"1", PresetDefault}, {"2", PresetMin}, {"3", PresetMedium}, {"4", PresetMax}, {"5", PresetCustom}}
	parts := make([]string, 0, len(items))
	for _, it := range items {
		label := it.key + ":" + it.id
		if m.activePreset == it.id {
			parts = append(parts, lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArNight)).Background(lipgloss.Color(colorArSun)).Padding(0, 1).Render(label))
		} else {
			parts = append(parts, m.styles.subtle.Render("["+label+"]"))
		}
	}
	return strings.Join(parts, " ")
}

func tierBadge(tier string) string {
	color := colorArSky
	switch tier {
	case "P0":
		color = colorArDeny
	case "P1":
		color = colorArSun
	}
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(color)).Render("[" + tier + "]")
}
