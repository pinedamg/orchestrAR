package installer

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
)

func TestRenderBannerContainsBrandAndSubtitle(t *testing.T) {
	full := RenderBanner("v2.0.0", 100)
	if !strings.Contains(full, "v2.0.0") || !strings.Contains(full, "Zero-Token") || !strings.Contains(full, "☀") {
		t.Fatalf("expected version, sun emblem, and subtitle in banner, got:\n%s", full)
	}
	if strings.Count(full, "\n") < 4 {
		t.Fatalf("expected multi-line ASCII banner at width 100, got:\n%s", full)
	}
	compact := RenderBanner("v2.0.0", 50)
	if !strings.Contains(compact, "orchestr") || !strings.Contains(compact, "AR") || !strings.Contains(compact, "v2.0.0") {
		t.Fatalf("expected compact fallback banner, got:\n%s", compact)
	}
}

func TestHarnessPresetsAndTOMLRoundTrip(t *testing.T) {
	base := config.DefaultConfig()

	defPreset, err := ApplyHarnessPreset(base, PresetDefault)
	if err != nil {
		t.Fatalf("default preset failed: %v", err)
	}
	if defPreset.Limits.MaxFileLines != 300 || defPreset.Architecture.Preset != "off" {
		t.Fatalf("unexpected default preset: %+v", defPreset)
	}

	med, err := ApplyHarnessPreset(base, PresetMedium)
	if err != nil {
		t.Fatalf("medium preset failed: %v", err)
	}
	if med.Architecture.Preset != "hexagonal" || !med.Breaker.Enabled || med.Breaker.Action != "warn" {
		t.Fatalf("unexpected medium preset: %+v", med)
	}

	strict, err := ApplyHarnessPreset(base, PresetMax)
	if err != nil {
		t.Fatalf("max preset failed: %v", err)
	}
	if strict.Architecture.Preset != "hexagonal" || !strict.SpecGate.Enabled || !strict.Breaker.Enabled || strict.Limits.MaxFileLines != 250 {
		t.Fatalf("unexpected max preset: %+v", strict)
	}

	// Legacy aliases remain valid.
	if _, err := ApplyHarnessPreset(base, "strict"); err != nil {
		t.Fatalf("strict alias failed: %v", err)
	}
	if _, err := ApplyHarnessPreset(base, "recommended"); err != nil {
		t.Fatalf("recommended alias failed: %v", err)
	}
	if _, err := ApplyHarnessPreset(base, "minimal"); err != nil {
		t.Fatalf("minimal alias failed: %v", err)
	}

	minimal, err := ApplyHarnessPreset(base, PresetMin)
	if err != nil {
		t.Fatalf("min preset failed: %v", err)
	}
	if minimal.Limits.MaxFileLines != 0 || minimal.TDD.Mode != "off" || minimal.Stop.Enabled || !minimal.AntiCheat.Enabled {
		t.Fatalf("unexpected min preset: %+v", minimal)
	}

	if _, err := ApplyHarnessPreset(base, "bogus"); err == nil {
		t.Fatal("expected error on bogus preset")
	}

	raw, err := MarshalConfigTOML(strict)
	if err != nil {
		t.Fatalf("MarshalConfigTOML failed: %v", err)
	}
	if !strings.Contains(string(raw), "max_file_lines = 250") || !strings.Contains(string(raw), "preset = 'hexagonal'") {
		t.Fatalf("unexpected TOML output:\n%s", string(raw))
	}

	sel, err := ParseHarnessList("shell_safety,line_budget")
	if err != nil {
		t.Fatalf("ParseHarnessList failed: %v", err)
	}
	applied := ApplyHarnessSelection(base, sel)
	if !IsHarnessEnabled(applied, "shell_safety") || !IsHarnessEnabled(applied, "line_budget") || IsHarnessEnabled(applied, "stop_gate") {
		t.Fatalf("unexpected harness selection applied: stop=%v limits=%d", applied.Stop.Enabled, applied.Limits.MaxFileLines)
	}
}

func TestHarnessConfigModelToggleEditAndPreset(t *testing.T) {
	m := NewHarnessConfigModel(config.DefaultConfig(), false)
	update := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(HarnessConfigModel)
	}

	viewList := m.RenderBody()
	for _, want := range []string{"GLOBAL", "repo", "default", "min", "medium", "max", "custom"} {
		if !strings.Contains(strings.ToLower(viewList), strings.ToLower(want)) {
			t.Fatalf("expected harness list view to contain %q, got:\n%s", want, viewList)
		}
	}

	// Preset '4' -> max (hexagonal)
	update(keyPress('4', "4"))
	if m.Config().Architecture.Preset != "hexagonal" || m.ActivePreset() != PresetMax {
		t.Fatalf("expected max/hexagonal after pressing 4, got preset=%q arch=%q", m.ActivePreset(), m.Config().Architecture.Preset)
	}

	// Preset '3' -> medium (hexagonal + breaker warn)
	update(keyPress('3', "3"))
	if m.ActivePreset() != PresetMedium || m.Config().Breaker.Action != "warn" {
		t.Fatalf("expected medium preset after pressing 3, got %q / %q", m.ActivePreset(), m.Config().Breaker.Action)
	}

	// Open line_budget settings with 'e' and edit max_file_lines to 280 -> switches preset to custom
	update(keyPress('e', "e"))
	if !m.InEditor() {
		t.Fatal("expected editor open after pressing e")
	}
	edView := m.RenderBody()
	if !strings.Contains(strings.ToLower(edView), "archivo") && !strings.Contains(strings.ToLower(edView), "file") {
		t.Fatalf("expected human field help in editor view, got:\n%s", edView)
	}
	// Cursor 0 is enabled bool, move down to max_file_lines (index 1)
	update(keyPress(tea.KeyDown, ""))
	update(keyPress(tea.KeyEnter, ""))
	if !m.EditingField() {
		t.Fatal("expected field edit mode active")
	}
	for i := 0; i < 6; i++ {
		update(keyPress(tea.KeyBackspace, ""))
	}
	for _, r := range "280" {
		update(keyPress(r, string(r)))
	}
	update(keyPress(tea.KeyEnter, ""))
	if m.Config().Limits.MaxFileLines != 280 {
		t.Fatalf("expected max_file_lines=280, got %d", m.Config().Limits.MaxFileLines)
	}
	if m.ActivePreset() != PresetCustom {
		t.Fatalf("expected active preset to switch to custom after edit, got %q", m.ActivePreset())
	}

	// Guided walkthrough mode ('g') steps through 1/8 -> 2/8
	update(keyPress(tea.KeyEscape, ""))
	if m.InEditor() {
		t.Fatal("expected back in list after esc")
	}
	update(keyPress('g', "g"))
	if !m.Walkthrough() || !strings.Contains(m.RenderBody(), "1/8") {
		t.Fatalf("expected guided walkthrough 1/8, got:\n%s", m.RenderBody())
	}
	update(keyPress('n', "n"))
	if !strings.Contains(m.RenderBody(), "2/8") {
		t.Fatalf("expected guided walkthrough 2/8 after 'n', got:\n%s", m.RenderBody())
	}
	update(keyPress(tea.KeyEscape, ""))
	update(keyPress(tea.KeyEnter, ""))
	if !m.Confirmed() || m.Cancelled() {
		t.Fatalf("expected confirmed=true cancelled=false, got %v/%v", m.Confirmed(), m.Cancelled())
	}
}

func TestWizardModelFullFlow(t *testing.T) {
	hosts := sampleHosts(true, true, false)
	m := NewWizardModel(hosts, config.DefaultConfig(), "v2.0.0")
	update := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(WizardModel)
	}

	view0 := m.View().Content
	if !strings.Contains(view0, "1. Hosts") || !strings.Contains(view0, "v2.0.0") {
		t.Fatalf("step 0 view missing banner/steps:\n%s", view0)
	}

	// Step 0 -> Step 1 (Harnesses)
	update(keyPress(tea.KeyEnter, ""))
	if m.Step() != WizardStepHarnesses {
		t.Fatalf("expected step harnesses, got %d", m.Step())
	}
	update(keyPress('4', "4")) // max preset
	view1 := m.View().Content
	if !strings.Contains(view1, "Line Budget") || !strings.Contains(view1, "Shell Safety") {
		t.Fatalf("step 1 view missing human harness titles:\n%s", view1)
	}

	// Step 1 -> Step 2 (Confirm)
	update(keyPress(tea.KeyEnter, ""))
	if m.Step() != WizardStepConfirm {
		t.Fatalf("expected step confirm, got %d", m.Step())
	}
	view2 := m.View().Content
	if !strings.Contains(view2, "hexagonal") || !strings.Contains(view2, "Antigravity") || !strings.Contains(strings.ToLower(view2), "global") {
		t.Fatalf("step 2 confirm view missing summary:\n%s", view2)
	}

	// Confirm install
	update(keyPress(tea.KeyEnter, ""))
	if !m.Confirmed() || m.Cancelled() {
		t.Fatalf("expected wizard confirmed, got %v/%v", m.Confirmed(), m.Cancelled())
	}
	wantHosts := []hostdetect.HostID{hostdetect.HostAntigravity, hostdetect.HostClaude}
	if !reflect.DeepEqual(m.SelectedHosts(), wantHosts) {
		t.Fatalf("want hosts %v, got %v", wantHosts, m.SelectedHosts())
	}
	if m.Config().Architecture.Preset != "hexagonal" {
		t.Fatalf("expected hexagonal preset retained, got %q", m.Config().Architecture.Preset)
	}
}
