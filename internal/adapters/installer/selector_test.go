package installer

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/hostdetect"
)

func sampleHosts(detected ...bool) []hostdetect.HostStatus {
	d := func(i int) bool { return i < len(detected) && detected[i] }
	return []hostdetect.HostStatus{
		{ID: hostdetect.HostAntigravity, DisplayName: "Antigravity", Detected: d(0), Reason: "dir ~/.gemini/config", TargetPath: "/h/.gemini/config/plugins/orchestrar"},
		{ID: hostdetect.HostClaude, DisplayName: "Claude Code", Detected: d(1), Reason: "bin /usr/bin/claude", TargetPath: "/h/.claude/settings.json"},
		{ID: hostdetect.HostCodex, DisplayName: "Codex CLI", Detected: d(2), Reason: "not found", TargetPath: "/h/.codex/hooks.json"},
	}
}

func keyPress(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text}
}

func TestSelectorPreselection(t *testing.T) {
	m := NewSelectorModel(sampleHosts(true, true, false))
	want := []hostdetect.HostID{hostdetect.HostAntigravity, hostdetect.HostClaude}
	if got := m.Selected(); !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}

	none := NewSelectorModel(sampleHosts(false, false, false))
	wantFallback := []hostdetect.HostID{hostdetect.HostAntigravity}
	if got := none.Selected(); !reflect.DeepEqual(got, wantFallback) {
		t.Fatalf("fallback want %v, got %v", wantFallback, got)
	}
}

func TestSelectorKeysNavigationToggleAllNoneConfirm(t *testing.T) {
	m := NewSelectorModel(sampleHosts(true, false, false))

	update := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(SelectorModel)
	}

	update(keyPress(tea.KeyDown, ""))
	update(keyPress(tea.KeySpace, " "))
	want := []hostdetect.HostID{hostdetect.HostAntigravity, hostdetect.HostClaude}
	if got := m.Selected(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after down+space: want %v, got %v", want, got)
	}

	update(keyPress('j', "j"))
	update(keyPress(tea.KeySpace, " "))
	wantAll := []hostdetect.HostID{hostdetect.HostAntigravity, hostdetect.HostClaude, hostdetect.HostCodex}
	if got := m.Selected(); !reflect.DeepEqual(got, wantAll) {
		t.Fatalf("after j+space: want %v, got %v", wantAll, got)
	}

	update(keyPress('n', "n"))
	if len(m.Selected()) != 0 {
		t.Fatalf("after n: expected empty, got %v", m.Selected())
	}
	update(keyPress(tea.KeyEnter, ""))
	if m.Confirmed() {
		t.Fatalf("expected confirm blocked when 0 hosts selected")
	}
	if !strings.Contains(strings.ToLower(m.View().Content), "host") {
		t.Fatalf("expected inline error message on 0 hosts, got:\n%s", m.View().Content)
	}

	update(keyPress('a', "a"))
	if !reflect.DeepEqual(m.Selected(), wantAll) {
		t.Fatalf("after a: want %v, got %v", wantAll, m.Selected())
	}

	update(keyPress('k', "k"))
	update(keyPress(tea.KeyUp, ""))
	update(keyPress(tea.KeyEnter, ""))
	if !m.Confirmed() || m.Cancelled() {
		t.Fatalf("expected confirmed=true cancelled=false, got %v/%v", m.Confirmed(), m.Cancelled())
	}

	view := m.View().Content
	for _, needle := range []string{"Antigravity", "Claude Code", "Codex CLI", "FOUND", "NOT FOUND", "[x]", "/h/.claude/settings.json"} {
		if !strings.Contains(view, needle) {
			t.Errorf("view missing %q:\n%s", needle, view)
		}
	}
}

func TestSelectorCancel(t *testing.T) {
	for _, msg := range []tea.KeyPressMsg{
		keyPress('q', "q"),
		keyPress(tea.KeyEscape, ""),
		{Code: 'c', Mod: tea.ModCtrl},
	} {
		m := NewSelectorModel(sampleHosts(true, false, false))
		next, _ := m.Update(msg)
		got := next.(SelectorModel)
		if !got.Cancelled() || got.Confirmed() {
			t.Fatalf("msg %v: expected cancelled=true confirmed=false", msg)
		}
	}
}
