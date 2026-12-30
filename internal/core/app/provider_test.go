package app

import (
	"context"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestDispatcherCopiesProviderAndSessionTitle(t *testing.T) {
	sink := &stubSink{}
	d := NewDispatcher([]ports.Harness{
		stubHarness{name: "shell_safety", kind: domain.EventPreCommand, decision: domain.AllowDecision("shell_safety")},
	}, nil, sink)

	_ = d.Evaluate(context.Background(), domain.Event{
		Kind:           domain.EventPreCommand,
		Mode:           domain.ModeHook,
		CWD:            "/work/orchestrAR",
		ConversationID: "claude-1234",
		Provider:       "claude",
		SessionTitle:   "Refactor auth middleware",
		ToolName:       "Bash",
		Command:        "go test ./...",
	})

	if len(sink.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(sink.entries))
	}
	e := sink.entries[0]
	if e.Provider != "claude" || e.SessionTitle != "Refactor auth middleware" {
		t.Fatalf("expected provider=claude and session title copied, got provider=%q title=%q", e.Provider, e.SessionTitle)
	}
}

func TestNormalizeEntryInfersProvider(t *testing.T) {
	claudeLegacy := NormalizeEntry(ports.TelemetryEntry{ToolName: "Bash", Rule: "shell_safety"})
	if claudeLegacy.Provider != "claude" {
		t.Fatalf("expected claude inferred for Bash, got %q", claudeLegacy.Provider)
	}
	agyLegacy := NormalizeEntry(ports.TelemetryEntry{ToolName: "run_command", Rule: "shell_safety"})
	if agyLegacy.Provider != "antigravity" {
		t.Fatalf("expected antigravity inferred for run_command, got %q", agyLegacy.Provider)
	}
	explicit := NormalizeEntry(ports.TelemetryEntry{Provider: "codex", ToolName: "Bash", SessionTitle: "  Fix build  "})
	if explicit.Provider != "codex" || explicit.SessionTitle != "Fix build" {
		t.Fatalf("expected explicit provider preserved and title trimmed, got %q / %q", explicit.Provider, explicit.SessionTitle)
	}
}

func TestFilterAndEfficacyByProviderAndSessionTitle(t *testing.T) {
	entries := []ports.TelemetryEntry{
		{Provider: "antigravity", ConversationID: "agy-1111", SessionTitle: "Deploy pipeline", Decision: domain.DecisionAllow, Rule: "shell_safety"},
		{Provider: "claude", ConversationID: "cld-2222", SessionTitle: "Auth refactor", Decision: domain.DecisionDeny, Rule: "line_budget"},
		{Provider: "codex", ConversationID: "cdx-3333", SessionTitle: "Fix lint rules", Decision: domain.DecisionWarn, Rule: "go:gofmt"},
	}

	got := FilterEntries(entries, EventFilter{Provider: "agy"})
	if len(got) != 1 || got[0].ConversationID != "agy-1111" {
		t.Fatalf("expected agy alias match, got %+v", got)
	}
	got = FilterEntries(entries, EventFilter{Provider: "claudecode"})
	if len(got) != 1 || got[0].ConversationID != "cld-2222" {
		t.Fatalf("expected claudecode alias match, got %+v", got)
	}
	got = FilterEntries(entries, EventFilter{Session: "lint"})
	if len(got) != 1 || got[0].ConversationID != "cdx-3333" {
		t.Fatalf("expected session title substring match, got %+v", got)
	}

	rep := ComputeEfficacy(entries, nil)
	if len(rep.ByProvider) != 3 {
		t.Fatalf("expected 3 provider buckets, got %+v", rep.ByProvider)
	}
	labels := map[string]string{}
	for _, b := range rep.BySession {
		labels[b.Key] = b.Label
	}
	if labels["cld-2222"] != "Auth refactor" {
		t.Fatalf("expected BySession label populated, got %+v", rep.BySession)
	}

	// Provider badge aliases (cld, cdx, ap)
	if got := FilterEntries(entries, EventFilter{Provider: "cld"}); len(got) != 1 || got[0].Provider != "claude" {
		t.Fatalf("expected cld alias match, got %+v", got)
	}
	if got := FilterEntries(entries, EventFilter{Provider: "cdx"}); len(got) != 1 || got[0].Provider != "codex" {
		t.Fatalf("expected cdx alias match, got %+v", got)
	}

	// Claude Write verb -> Wrote
	sum := BuildSummary(ports.TelemetryEntry{HookKind: "pre_write", ToolName: "Write", Target: "a.go", Decision: domain.DecisionAllow})
	if len(sum) < 5 || sum[:5] != "Wrote" {
		t.Fatalf("expected Wrote for Claude Write tool, got %q", sum)
	}

	// classifyRiskTier picks highest tier across merged rules (P0 beats P2)
	mixed := ComputeEfficacy([]ports.TelemetryEntry{
		{HookKind: "pre_write", Rule: "line_budget,anti_cheat_guard", Decision: domain.DecisionDeny, Target: "x.go", StepIdx: 1},
	}, nil)
	if mixed.P0SecuritySaves != 1 || mixed.P2HygieneHits != 0 {
		t.Fatalf("expected P0=1 P2=0 for line_budget,anti_cheat_guard, got P0=%d P2=%d", mixed.P0SecuritySaves, mixed.P2HygieneHits)
	}

	// Recovery must not credit negative StepIdx deltas (step 10 -> step 1)
	neg := ComputeEfficacy([]ports.TelemetryEntry{
		{HookKind: "pre_write", Rule: "line_budget", Decision: domain.DecisionDeny, Target: "y.go", ConversationID: "s1", StepIdx: 10},
		{HookKind: "pre_write", Rule: "", Decision: domain.DecisionAllow, Target: "y.go", ConversationID: "s1", StepIdx: 1},
	}, nil)
	if neg.RecoveredCount != 0 {
		t.Fatalf("expected 0 recoveries for negative step delta, got %d", neg.RecoveredCount)
	}

	// compactReason must be rune-safe for UTF-8 strings
	utf := compactReason("áéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóúáéíóú")
	if len([]rune(utf)) > 120 {
		t.Fatalf("expected compactReason <= 120 runes, got %d", len([]rune(utf)))
	}
}
