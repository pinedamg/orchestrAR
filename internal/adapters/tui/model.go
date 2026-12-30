package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const (
	defaultWidth  = 120
	defaultHeight = 36
)

var decisionCycle = []string{"deny", "force_ask", "warn", "allow"}

// Options configures the orchestrAR watch live TUI.
type Options struct {
	CWD     string
	DataDir string
	Filter  app.EventFilter
	Width   int
	Height  int
	NoWatch bool
}

// Model implements charm.land/bubbletea/v2.Model for live governance observability.
type Model struct {
	opts        Options
	st          styles
	snap        Snapshot
	filter      app.EventFilter
	filtered    []ports.TelemetryEntry
	efficacy    app.EfficacyReport
	cursor      int
	autoFollow  bool
	showDetail  bool
	searchMode  bool
	searchBuf   string
	searchQuery string
	width       int
	height      int
	watchCh     chan struct{}
}

// NewModel builds an initialized TUI model from the current telemetry snapshot.
func NewModel(opts Options) Model {
	w := opts.Width
	if w <= 0 {
		w = defaultWidth
	}
	h := opts.Height
	if h <= 0 {
		h = defaultHeight
	}
	m := Model{
		opts:       opts,
		st:         newStyles(),
		snap:       LoadSnapshot(opts.CWD, opts.DataDir),
		filter:     opts.Filter,
		autoFollow: true,
		width:      w,
		height:     h,
	}
	m.recompute()
	return m
}

// Run launches the interactive full-screen Bubble Tea v2 dashboard.
func Run(opts Options) error {
	m := NewModel(opts)
	if !opts.NoWatch {
		ch, cleanup := startFSWatcher(m.snap.DataDir)
		m.watchCh = ch
		defer cleanup()
	}
	_, err := tea.NewProgram(m).Run()
	return err
}

// RenderOnce renders a single non-interactive snapshot suitable for --once mode or CI inspection.
func RenderOnce(opts Options) (string, error) {
	m := NewModel(opts)
	return m.renderScreen(), nil
}

func (m Model) Init() tea.Cmd {
	if m.opts.NoWatch {
		return tickPoll()
	}
	return tea.Batch(waitFSChange(m.watchCh), tickPoll())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case pollTickMsg:
		return m, tea.Batch(reloadCmd(m.opts.CWD, m.opts.DataDir), tickPoll())
	case fsChangeMsg:
		if m.watchCh != nil {
			return m, tea.Batch(reloadCmd(m.opts.CWD, m.opts.DataDir), waitFSChange(m.watchCh))
		}
		return m, reloadCmd(m.opts.CWD, m.opts.DataDir)
	case refreshMsg:
		m.snap = msg.snap
		m.recompute()
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) View() tea.View {
	v := tea.NewView(m.renderScreen())
	v.AltScreen = true
	v.WindowTitle = "orchestrAR watch"
	return v
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.searchMode {
		switch msg.Code {
		case tea.KeyEscape:
			m.searchMode = false
			m.searchBuf = ""
			m.searchQuery = ""
			m.recompute()
			return m, nil
		case tea.KeyEnter:
			m.searchMode = false
			m.searchQuery = m.searchBuf
			m.recompute()
			return m, nil
		case tea.KeyBackspace:
			if len(m.searchBuf) > 0 {
				r := []rune(m.searchBuf)
				m.searchBuf = string(r[:len(r)-1])
				m.searchQuery = m.searchBuf
				m.recompute()
			}
			return m, nil
		default:
			if msg.Text != "" {
				m.searchBuf += msg.Text
				m.searchQuery = m.searchBuf
				m.recompute()
			}
			return m, nil
		}
	}

	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "j", "down":
		if m.cursor < len(m.filtered)-1 {
			m.cursor++
			m.autoFollow = m.cursor == len(m.filtered)-1
		}
	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
			m.autoFollow = false
		}
	case "G":
		if len(m.filtered) > 0 {
			m.cursor = len(m.filtered) - 1
			m.autoFollow = true
		}
	case "g":
		m.cursor = 0
		m.autoFollow = false
	case "enter":
		if len(m.filtered) > 0 {
			m.showDetail = !m.showDetail
		}
	case "r":
		m.filter.Repo = cycleValue(m.snap.Repos, m.filter.Repo)
		m.recompute()
	case "p":
		m.filter.Provider = cycleValue(m.snap.Providers, normalizeProvider(m.filter.Provider))
		m.recompute()
	case "f":
		m.filter.Folder = cycleValue(m.snap.Folders, m.filter.Folder)
		m.recompute()
	case "s":
		m.filter.Session = cycleValue(m.snap.Sessions, m.filter.Session)
		m.recompute()
	case "d":
		m.filter.Decision = cycleValue(decisionCycle, m.filter.Decision)
		m.recompute()
	case "/":
		m.searchMode = true
		m.searchBuf = m.searchQuery
	case "c":
		m.filter = app.EventFilter{}
		m.searchQuery = ""
		m.searchBuf = ""
		m.searchMode = false
		m.recompute()
	case "esc":
		if m.showDetail {
			m.showDetail = false
		} else if m.searchQuery != "" {
			m.searchQuery = ""
			m.searchBuf = ""
			m.recompute()
		}
	}
	return m, nil
}

func (m *Model) recompute() {
	base := app.FilterEntries(m.snap.Entries, m.filter)
	if q := strings.ToLower(strings.TrimSpace(m.searchQuery)); q != "" {
		matched := make([]ports.TelemetryEntry, 0, len(base))
		for _, e := range base {
			hay := strings.ToLower(fmt.Sprintf("%s %s %s %s %s %s %s %s", e.Repo, e.Folder, e.Provider, e.ConversationID, e.SessionTitle, e.Target, e.Rule, e.Summary))
			if strings.Contains(hay, q) {
				matched = append(matched, e)
			}
		}
		base = matched
	}
	m.filtered = base
	m.efficacy = app.ComputeEfficacy(base, m.snap.EnabledHarnesses)
	if len(m.filtered) == 0 {
		m.cursor = 0
		return
	}
	if m.autoFollow || m.cursor >= len(m.filtered) {
		m.cursor = len(m.filtered) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func normalizeProvider(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "agy":
		return "antigravity"
	case "cld":
		return "claude"
	case "cdx":
		return "codex"
	case "ap":
		return "agentplugins"
	default:
		return strings.ToLower(strings.TrimSpace(p))
	}
}

func cycleValue(options []string, current string) string {
	if len(options) == 0 {
		return ""
	}
	if current == "" {
		return options[0]
	}
	for i, opt := range options {
		if opt == current {
			if i+1 < len(options) {
				return options[i+1]
			}
			return ""
		}
	}
	return options[0]
}
