package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func seedTestEnv(t *testing.T) (repo, dataDir string) {
	t.Helper()
	repo = "/work/orchestrAR"
	dataDir = t.TempDir()
	sink := telemetry.NewJSONLSink(filepath.Join(dataDir, "events.jsonl"), 5)

	records := []ports.TelemetryEntry{
		{
			SchemaVersion:  2,
			TS:             "2026-12-25T20:00:01Z",
			HookKind:       "pre_write",
			Repo:           "/work/orchestrAR",
			Folder:         "internal/core/app",
			ConversationID: "conv-1111",
			StepIdx:        1,
			ToolCallID:     "tc-1",
			Model:          "gemini-test",
			ToolName:       "edit_file",
			Target:         "internal/core/app/dispatcher.go",
			LinesDelta:     12,
			Rule:           "line_budget",
			Decision:       domain.DecisionDeny,
			Reason:         "file exceeds 300 lines",
			LatencyMS:      0.42,
			Evaluated: []ports.HarnessEval{
				{Name: "line_budget", Decision: domain.DecisionDeny, LatencyUS: 190},
				{Name: "arch_layers", Decision: domain.DecisionAllow, LatencyUS: 45},
			},
		},
		{
			SchemaVersion:  2,
			TS:             "2026-12-25T20:00:02Z",
			HookKind:       "pre_command",
			Repo:           "/work/orchestrAR",
			Folder:         "cmd/orchestrar",
			ConversationID: "conv-1111",
			StepIdx:        2,
			ToolCallID:     "tc-2",
			Target:         "git push origin main",
			Rule:           "shell_safety",
			Decision:       domain.DecisionForceAsk,
			Reason:         "pushing to main requires confirmation",
			LatencyMS:      0.21,
			Evaluated: []ports.HarnessEval{
				{Name: "shell_safety", Decision: domain.DecisionForceAsk, LatencyUS: 110},
			},
		},
		{
			SchemaVersion:  2,
			TS:             "2026-12-25T20:00:03Z",
			HookKind:       "pre_write",
			Repo:           "/work/concierge",
			Folder:         "src/services",
			ConversationID: "conv-2222",
			StepIdx:        3,
			ToolCallID:     "tc-3",
			Target:         "src/services/bot.ts",
			Decision:       domain.DecisionAllow,
			LatencyMS:      0.08,
			Evaluated: []ports.HarnessEval{
				{Name: "line_budget", Decision: domain.DecisionAllow, LatencyUS: 35},
			},
		},
	}
	for _, r := range records {
		if err := sink.Record(r); err != nil {
			t.Fatal(err)
		}
	}

	store := state.NewFileStore(dataDir)
	_ = store.Save(ports.SessionState{
		RepoRoot:       repo,
		ConversationID: "conv-1111",
		TDD:            &ports.TDDState{RedAtUnix: time.Now().Unix(), Command: "go test ./...", Error: "fail"},
	})
	return repo, dataDir
}

func keyRune(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func keySpecial(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

func TestRenderOnceContainsKPIsLivenessAndHumanSummary(t *testing.T) {
	repo, dataDir := seedTestEnv(t)
	out, err := RenderOnce(Options{
		CWD:     repo,
		DataDir: dataDir,
		Width:   120,
		Height:  36,
	})
	if err != nil {
		t.Fatalf("RenderOnce failed: %v", err)
	}
	for _, want := range []string{"orchestrAR", "Liveness", "line_budget", "shell_safety", "Blocked by line_budget", "concierge"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected RenderOnce output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestModelInteractiveFiltersAndDetailDrawer(t *testing.T) {
	repo, dataDir := seedTestEnv(t)
	m := NewModel(Options{
		CWD:     repo,
		DataDir: dataDir,
		Width:   120,
		Height:  36,
	})

	// Initial state should have all 3 events.
	if len(m.filtered) != 3 {
		t.Fatalf("expected 3 initial events, got %d", len(m.filtered))
	}

	// 'r' cycles repo filter (first specific repo narrows list).
	next, _ := m.Update(keyRune('r'))
	m = next.(Model)
	if m.filter.Repo == "" || len(m.filtered) >= 3 {
		t.Fatalf("expected repo filter active, got repo=%q len=%d", m.filter.Repo, len(m.filtered))
	}

	// 'c' clears all filters.
	next, _ = m.Update(keyRune('c'))
	m = next.(Model)
	if m.filter.Repo != "" || len(m.filtered) != 3 {
		t.Fatalf("expected cleared filters, got filter=%+v len=%d", m.filter, len(m.filtered))
	}

	// 'f' cycles folder filter.
	next, _ = m.Update(keyRune('f'))
	m = next.(Model)
	if m.filter.Folder == "" || len(m.filtered) >= 3 {
		t.Fatalf("expected folder filter active, got folder=%q len=%d", m.filter.Folder, len(m.filtered))
	}
	next, _ = m.Update(keyRune('c'))
	m = next.(Model)

	// 's' cycles session filter.
	next, _ = m.Update(keyRune('s'))
	m = next.(Model)
	if m.filter.Session == "" || len(m.filtered) >= 3 {
		t.Fatalf("expected session filter active, got session=%q len=%d", m.filter.Session, len(m.filtered))
	}
	next, _ = m.Update(keyRune('c'))
	m = next.(Model)

	// 'd' cycles decision filter (all -> deny -> force_ask -> warn -> all).
	next, _ = m.Update(keyRune('d'))
	m = next.(Model)
	if m.filter.Decision != "deny" || len(m.filtered) != 1 {
		t.Fatalf("expected decision=deny with 1 event, got decision=%q len=%d", m.filter.Decision, len(m.filtered))
	}
	next, _ = m.Update(keyRune('c'))
	m = next.(Model)

	// '/' enters search mode, typing filters summaries, esc clears search.
	next, _ = m.Update(keyRune('/'))
	m = next.(Model)
	for _, ch := range "bot.ts" {
		next, _ = m.Update(keyRune(ch))
		m = next.(Model)
	}
	if len(m.filtered) != 1 || !strings.Contains(m.filtered[0].Target, "bot.ts") {
		t.Fatalf("expected search match for bot.ts, got %+v", m.filtered)
	}
	next, _ = m.Update(keySpecial(tea.KeyEscape))
	m = next.(Model)
	if m.searchMode || m.searchQuery != "" || len(m.filtered) != 3 {
		t.Fatalf("expected esc to exit and clear search, got searchMode=%v query=%q len=%d", m.searchMode, m.searchQuery, len(m.filtered))
	}

	// 'enter' toggles detail inspector drawer showing per-harness us timings.
	next, _ = m.Update(keySpecial(tea.KeyEnter))
	m = next.(Model)
	view := m.View()
	if !m.showDetail || !strings.Contains(view.Content, "us") {
		t.Fatalf("expected detail drawer open with harness timing in View(), showDetail=%v content=\n%s", m.showDetail, view.Content)
	}
	if !view.AltScreen {
		t.Fatal("expected View().AltScreen == true")
	}
}
