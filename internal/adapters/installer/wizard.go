package installer

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	WizardStepHosts     = 0
	WizardStepHarnesses = 1
	WizardStepConfirm   = 2
)

// WizardModel is the multi-step Bubble Tea v2 installer TUI with ASCII banner,
// host selection, harness on/off + settings configuration, and review summary.
type WizardModel struct {
	version    string
	width      int
	step       int
	hostSel    SelectorModel
	harness    HarnessConfigModel
	confirmErr string
	confirmed  bool
	cancelled  bool
	styles     selectorStyles
}

// NewWizardModel constructs a 3-step install wizard model.
func NewWizardModel(hosts []hostdetect.HostStatus, initialCfg domain.Config, version string) WizardModel {
	return WizardModel{
		version: version,
		width:   96,
		step:    WizardStepHosts,
		hostSel: NewSelectorModel(hosts),
		harness: NewHarnessConfigModel(initialCfg, true),
		styles:  newSelectorStyles(),
	}
}

func (m WizardModel) Step() int                          { return m.step }
func (m WizardModel) SelectedHosts() []hostdetect.HostID { return m.hostSel.Selected() }
func (m WizardModel) Config() domain.Config              { return m.harness.Config() }
func (m WizardModel) Confirmed() bool                    { return m.confirmed }
func (m WizardModel) Cancelled() bool                    { return m.cancelled }
func (m WizardModel) Init() tea.Cmd                      { return nil }

func (m WizardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = ws.Width
		m.harness.SetWidth(ws.Width)
		return m, nil
	}
	kp, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch m.step {
	case WizardStepHosts:
		next, _ := m.hostSel.Update(kp)
		m.hostSel = next.(SelectorModel)
		if m.hostSel.Cancelled() {
			m.cancelled = true
			return m, tea.Quit
		}
		if m.hostSel.Confirmed() {
			m.hostSel.confirmed = false
			m.step = WizardStepHarnesses
		}
	case WizardStepHarnesses:
		next, _ := m.harness.Update(kp)
		m.harness = next.(HarnessConfigModel)
		if m.harness.Cancelled() {
			m.cancelled = true
			return m, tea.Quit
		}
		if m.harness.WentBack() {
			m.harness.wentBack = false
			m.step = WizardStepHosts
			return m, nil
		}
		if m.harness.Confirmed() {
			m.harness.confirmed = false
			m.step = WizardStepConfirm
		}
	case WizardStepConfirm:
		switch kp.String() {
		case "enter":
			if len(m.hostSel.Selected()) == 0 {
				m.confirmErr = "Seleccioná al menos un host antes de confirmar (presioná b para volver)."
				return m, nil
			}
			m.confirmErr = ""
			m.confirmed = true
			return m, tea.Quit
		case "b", "left", "esc":
			m.confirmErr = ""
			m.step = WizardStepHarnesses
		case "q", "ctrl+c":
			m.cancelled = true
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m WizardModel) View() tea.View {
	var b strings.Builder
	b.WriteString(RenderBanner(m.version, m.width))
	b.WriteString("\n\n")
	b.WriteString(m.renderBreadcrumb())
	b.WriteString("\n\n")

	switch m.step {
	case WizardStepHosts:
		b.WriteString(m.hostSel.renderBody())
	case WizardStepHarnesses:
		b.WriteString(m.harness.RenderBody())
	case WizardStepConfirm:
		b.WriteString(m.renderConfirm())
	}
	return tea.NewView(b.String())
}

func (m WizardModel) renderBreadcrumb() string {
	labels := []string{"1. Hosts", "2. Harnesses", "3. Confirmar"}
	parts := make([]string, 0, len(labels))
	for i, l := range labels {
		switch {
		case i == m.step:
			parts = append(parts, lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArNight)).Background(lipgloss.Color(colorArSky)).Padding(0, 1).Render("● "+l))
		case i < m.step:
			parts = append(parts, m.styles.found.Render("✓ "+l))
		default:
			parts = append(parts, m.styles.subtle.Render("○ "+l))
		}
	}
	return strings.Join(parts, m.styles.subtle.Render("  ──  "))
}

func (m WizardModel) renderConfirm() string {
	var b strings.Builder
	b.WriteString(m.styles.title.Render("Revisá y confirmá la instalación:"))
	b.WriteString("\n\n")

	hosts := m.hostSel.Selected()
	hostNames := make([]string, 0, len(hosts))
	for _, id := range hosts {
		for _, h := range m.hostSel.hosts {
			if h.ID == id {
				hostNames = append(hostNames, h.DisplayName)
				break
			}
		}
	}
	if len(hostNames) == 0 {
		hostNames = []string{"(ninguno seleccionado — presioná b para volver)"}
	}
	fmt.Fprintf(&b, "  %s  %s\n", m.styles.checked.Render("Hosts:    "), strings.Join(hostNames, ", "))

	cfg := m.harness.Config()
	var onList []string
	for _, s := range BuiltinHarnessSpecs() {
		if s.IsEnabled(cfg) {
			onList = append(onList, fmt.Sprintf("%s (%s)", s.ID, s.Summary(cfg)))
		}
	}
	fmt.Fprintf(&b, "  %s  %d / 8 activos\n", m.styles.checked.Render("Harnesses:"), len(onList))
	for _, item := range onList {
		fmt.Fprintf(&b, "    %s %s\n", m.styles.found.Render("•"), item)
	}
	fmt.Fprintf(&b, "\n  %s  %s\n", m.styles.checked.Render("Perfil:"), m.styles.cursor.Render(m.harness.ActivePreset()))
	fmt.Fprintf(&b, "  %s  %s\n", m.styles.subtle.Render("Config global:"), m.styles.subtle.Render(config.ResolveGlobalConfigPath()))
	fmt.Fprintf(&b, "  %s\n", m.styles.subtle.Render("(Sobreescribible por repo o folder con un orchestrar.toml local.)"))
	if m.confirmErr != "" {
		fmt.Fprintf(&b, "\n  %s\n", lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorArDeny)).Render(m.confirmErr))
	}
	b.WriteString("\n")
	b.WriteString(m.styles.subtle.Render("enter instalar • b/esc atrás • q salir") + "\n")
	return b.String()
}

// RunInstallWizard runs the interactive 3-step Bubble Tea v2 installer wizard.
func RunInstallWizard(hosts []hostdetect.HostStatus, initialCfg domain.Config, version string) ([]hostdetect.HostID, domain.Config, bool, error) {
	finalModel, err := tea.NewProgram(NewWizardModel(hosts, initialCfg, version)).Run()
	if err != nil {
		return nil, initialCfg, false, fmt.Errorf("run install wizard: %w", err)
	}
	m, ok := finalModel.(WizardModel)
	if !ok {
		return nil, initialCfg, false, fmt.Errorf("unexpected wizard model type %T", finalModel)
	}
	return m.SelectedHosts(), m.Config(), m.Cancelled(), nil
}

type configuratorModel struct {
	version     string
	targetLabel string
	width       int
	harness     HarnessConfigModel
}

func (m configuratorModel) Init() tea.Cmd { return nil }
func (m configuratorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = ws.Width
		m.harness.SetWidth(ws.Width)
		return m, nil
	}
	next, cmd := m.harness.Update(msg)
	m.harness = next.(HarnessConfigModel)
	return m, cmd
}
func (m configuratorModel) View() tea.View {
	var b strings.Builder
	b.WriteString(RenderBanner(m.version, m.width))
	b.WriteString("\n")
	fmt.Fprintf(&b, " %s %s\n\n", lipgloss.NewStyle().Foreground(lipgloss.Color(colorArMuted)).Render("Destino:"), m.targetLabel)
	b.WriteString(m.harness.RenderBody())
	return tea.NewView(b.String())
}

// RunHarnessConfigurator launches the standalone Bubble Tea v2 harness configurator.
func RunHarnessConfigurator(initialCfg domain.Config, targetLabel, version string) (domain.Config, bool, error) {
	finalModel, err := tea.NewProgram(configuratorModel{
		version:     version,
		targetLabel: targetLabel,
		width:       96,
		harness:     NewHarnessConfigModel(initialCfg, false),
	}).Run()
	if err != nil {
		return initialCfg, false, fmt.Errorf("run harness configurator: %w", err)
	}
	m, ok := finalModel.(configuratorModel)
	if !ok {
		return initialCfg, false, fmt.Errorf("unexpected configurator model type %T", finalModel)
	}
	return m.harness.Config(), m.harness.Cancelled(), nil
}
