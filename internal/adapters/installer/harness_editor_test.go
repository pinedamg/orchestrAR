package installer

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
)

func TestDetectPresetAndRegexListField(t *testing.T) {
	base := config.DefaultConfig()
	for _, p := range []string{PresetDefault, PresetMin, PresetMedium, PresetMax} {
		cfg, err := ApplyHarnessPreset(base, p)
		if err != nil {
			t.Fatalf("apply %s: %v", p, err)
		}
		if got := DetectPreset(cfg); got != p {
			t.Fatalf("DetectPreset(%s) = %q", p, got)
		}
	}
	customCfg, _ := ApplyHarnessPreset(base, PresetDefault)
	customCfg.Limits.MaxFileLines = 277
	if got := DetectPreset(customCfg); got != PresetCustom {
		t.Fatalf("expected custom, got %q", got)
	}

	// Regex list field must split outside {...} quantifiers and reject invalid regex.
	var shellSpec HarnessSpec
	for _, s := range BuiltinHarnessSpecs() {
		if s.ID == "shell_safety" {
			shellSpec = s
		}
	}
	shellSpec.SetEnabled(&customCfg, false)
	if !shellSpec.IsEnabled(customCfg) {
		t.Fatalf("shell_safety P0 must remain enabled after SetEnabled(false)")
	}
	var denyField HarnessField
	for _, f := range shellSpec.Fields {
		if f.Key == "deny_patterns" {
			denyField = f
		}
	}
	if err := denyField.Set(&customCfg, `\d{1,3}, rm\s+-rf`); err != nil {
		t.Fatalf("valid regex with quantifier failed: %v", err)
	}
	want := []string{`\d{1,3}`, `rm\s+-rf`}
	if !reflect.DeepEqual(customCfg.Safety.DenyPatterns, want) {
		t.Fatalf("want %v, got %v", want, customCfg.Safety.DenyPatterns)
	}
	if err := denyField.Set(&customCfg, `[unclosed`); err == nil {
		t.Fatalf("expected error on invalid regex")
	}
}

func TestHarnessEditorScopeLabelCtrlUAndWizardConfirmGuard(t *testing.T) {
	cfg := config.DefaultConfig()
	m := NewHarnessConfigModel(cfg, false)
	m.SetScopeLabel("settings LOCALES (./orchestrar.toml)")
	if !strings.Contains(m.RenderBody(), "settings LOCALES") {
		t.Fatalf("expected custom scope label in view")
	}
	// Ctrl+u clears edit buffer; Ctrl+c cancels.
	next, _ := m.Update(keyPress('e', "e"))
	m = next.(HarnessConfigModel)
	next, _ = m.Update(keyPress(tea.KeyDown, ""))
	m = next.(HarnessConfigModel)
	next, _ = m.Update(keyPress(tea.KeyEnter, ""))
	m = next.(HarnessConfigModel)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = next.(HarnessConfigModel)
	if m.editBuf != "" {
		t.Fatalf("expected ctrl+u to clear buffer, got %q", m.editBuf)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(HarnessConfigModel)
	if !m.Cancelled() {
		t.Fatalf("expected ctrl+c to cancel")
	}

	// WizardStepConfirm with 0 hosts must block confirmation.
	w := NewWizardModel(sampleHosts(false, false, false), cfg, "v2.0.0")
	for i := range w.hostSel.selected {
		w.hostSel.selected[i] = false
	}
	w.step = WizardStepConfirm
	wn, _ := w.Update(keyPress(tea.KeyEnter, ""))
	w = wn.(WizardModel)
	if w.Confirmed() {
		t.Fatalf("expected wizard confirm blocked with 0 hosts")
	}
}
