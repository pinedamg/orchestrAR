package installer

import (
	tea "charm.land/bubbletea/v2"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

// HarnessConfigModel is a Bubble Tea v2 model for toggling and tuning the 8 built-in harnesses.
type HarnessConfigModel struct {
	specs        []HarnessSpec
	cfg          domain.Config
	activePreset string
	cursor       int
	fieldCursor  int
	inEditor     bool
	walkthrough  bool
	editingField bool
	editBuf      string
	editErr      string
	width        int
	scopeLabel   string
	embedded     bool
	wentBack     bool
	confirmed    bool
	cancelled    bool
	styles       selectorStyles
}

// NewHarnessConfigModel initializes a HarnessConfigModel.
func NewHarnessConfigModel(cfg domain.Config, embedded bool) HarnessConfigModel {
	return HarnessConfigModel{
		specs:        BuiltinHarnessSpecs(),
		cfg:          cfg,
		activePreset: DetectPreset(cfg),
		width:        96,
		embedded:     embedded,
		styles:       newSelectorStyles(),
	}
}

func (m *HarnessConfigModel) SetWidth(w int)             { m.width = w }
func (m *HarnessConfigModel) SetScopeLabel(label string) { m.scopeLabel = label }

func (m HarnessConfigModel) Config() domain.Config { return m.cfg }
func (m HarnessConfigModel) ActivePreset() string  { return m.activePreset }
func (m HarnessConfigModel) InEditor() bool        { return m.inEditor }
func (m HarnessConfigModel) Walkthrough() bool     { return m.walkthrough }
func (m HarnessConfigModel) EditingField() bool    { return m.editingField }
func (m HarnessConfigModel) Confirmed() bool       { return m.confirmed }
func (m HarnessConfigModel) Cancelled() bool       { return m.cancelled }
func (m HarnessConfigModel) WentBack() bool        { return m.wentBack }
func (m HarnessConfigModel) Init() tea.Cmd         { return nil }

func (m HarnessConfigModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	kp, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	if m.editingField {
		return m.updateFieldEdit(kp)
	}
	if m.inEditor {
		return m.updateEditorList(kp)
	}
	return m.updateHarnessList(kp)
}

func (m HarnessConfigModel) updateHarnessList(kp tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch kp.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.specs)-1 {
			m.cursor++
		}
	case "space", " ":
		s := m.specs[m.cursor]
		s.SetEnabled(&m.cfg, !s.IsEnabled(m.cfg))
		m.activePreset = PresetCustom
	case "e", "right":
		m.inEditor = true
		m.walkthrough = false
		m.fieldCursor = 0
		m.editErr = ""
	case "g":
		m.inEditor = true
		m.walkthrough = true
		m.cursor = 0
		m.fieldCursor = 0
		m.editErr = ""
	case "1":
		m.applyPresetKey(PresetDefault)
	case "2":
		m.applyPresetKey(PresetMin)
	case "3":
		m.applyPresetKey(PresetMedium)
	case "4":
		m.applyPresetKey(PresetMax)
	case "5":
		m.activePreset = PresetCustom
	case "b", "left":
		if m.embedded {
			m.wentBack = true
			return m, nil
		}
	case "enter":
		m.confirmed = true
		if !m.embedded {
			return m, tea.Quit
		}
	case "q", "esc", "ctrl+c":
		m.cancelled = true
		if !m.embedded {
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *HarnessConfigModel) applyPresetKey(preset string) {
	if next, err := ApplyHarnessPreset(m.cfg, preset); err == nil {
		m.cfg = next
		m.activePreset = preset
	}
}

func (m HarnessConfigModel) updateEditorList(kp tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	spec := m.specs[m.cursor]
	switch kp.String() {
	case "up", "k":
		if m.fieldCursor > 0 {
			m.fieldCursor--
			m.editErr = ""
		}
	case "down", "j":
		if m.fieldCursor < len(spec.Fields)-1 {
			m.fieldCursor++
			m.editErr = ""
		}
	case "n":
		if m.walkthrough && m.cursor < len(m.specs)-1 {
			m.cursor++
			m.fieldCursor = 0
			m.editErr = ""
		}
	case "p":
		if m.walkthrough && m.cursor > 0 {
			m.cursor--
			m.fieldCursor = 0
			m.editErr = ""
		}
	case "space", " ", "enter":
		f := spec.Fields[m.fieldCursor]
		m.editErr = ""
		switch f.Kind {
		case "bool":
			_ = f.Set(&m.cfg, flipBool(f.Get(&m.cfg)))
			m.activePreset = PresetCustom
		case "enum":
			_ = f.Set(&m.cfg, cycleEnum(f.Options, f.Get(&m.cfg)))
			m.activePreset = PresetCustom
		default:
			m.editingField = true
			m.editBuf = f.Get(&m.cfg)
		}
	case "esc", "b", "left":
		m.inEditor = false
		m.walkthrough = false
		m.editErr = ""
	case "q", "ctrl+c":
		m.cancelled = true
		if !m.embedded {
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m HarnessConfigModel) updateFieldEdit(kp tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.specs[m.cursor].Fields[m.fieldCursor]
	switch kp.String() {
	case "ctrl+c":
		m.editingField = false
		m.cancelled = true
		if !m.embedded {
			return m, tea.Quit
		}
		return m, nil
	case "ctrl+u":
		m.editBuf = ""
		m.editErr = ""
		return m, nil
	}
	switch kp.Code {
	case tea.KeyEscape:
		m.editingField = false
		m.editErr = ""
	case tea.KeyEnter:
		if err := f.Set(&m.cfg, m.editBuf); err != nil {
			m.editErr = err.Error()
		} else {
			m.editingField = false
			m.editErr = ""
			m.activePreset = PresetCustom
		}
	case tea.KeyBackspace:
		r := []rune(m.editBuf)
		if len(r) > 0 {
			m.editBuf = string(r[:len(r)-1])
		}
	default:
		if kp.Text != "" {
			m.editBuf += kp.Text
		}
	}
	return m, nil
}

func flipBool(cur string) string {
	if cur == "true" {
		return "false"
	}
	return "true"
}

func cycleEnum(opts []string, cur string) string {
	if len(opts) == 0 {
		return cur
	}
	for i, o := range opts {
		if o == cur {
			return opts[(i+1)%len(opts)]
		}
	}
	return opts[0]
}
