package app

import (
	"context"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestDispatcherRecordsSchemaV2Telemetry(t *testing.T) {
	sink := &stubSink{}
	d := NewDispatcher([]ports.Harness{
		stubHarness{name: "line_budget", kind: domain.EventPreWrite, decision: domain.AllowDecision("line_budget")},
		stubHarness{name: "arch_layers", kind: domain.EventPreWrite, decision: domain.AllowDecision("arch_layers")},
	}, nil, sink)

	_ = d.Evaluate(context.Background(), domain.Event{
		Kind:           domain.EventPreWrite,
		Mode:           domain.ModeHook,
		RepoRoot:       "/work/orchestrAR",
		CWD:            "/work/orchestrAR",
		ConversationID: "conv-v2",
		StepIdx:        7,
		ToolCallID:     "toolu_42",
		ModelName:      "gemini-test",
		ToolName:       "edit_file",
		BypassKind:     "SKIP_TDD_RED_LOCK",
		VirtualFile: &domain.VirtualFile{
			Path:             "internal/core/app/sample.go",
			Exists:           true,
			ExistingLines:    10,
			ProspectiveLines: 24,
			Content:          "package app\n",
		},
	})

	if len(sink.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(sink.entries))
	}
	e := sink.entries[0]
	if e.SchemaVersion != 2 {
		t.Fatalf("SchemaVersion = %d, want 2", e.SchemaVersion)
	}
	if e.HookKind != "pre_write" {
		t.Fatalf("HookKind = %q, want pre_write", e.HookKind)
	}
	if e.Repo != "/work/orchestrAR" || e.Folder != "internal/core/app" || e.Target != "internal/core/app/sample.go" {
		t.Fatalf("unexpected location: repo=%q folder=%q target=%q", e.Repo, e.Folder, e.Target)
	}
	if e.LinesDelta != 14 {
		t.Fatalf("LinesDelta = %d, want 14", e.LinesDelta)
	}
	if len(e.ContentHash) != 12 {
		t.Fatalf("ContentHash = %q, want 12-char hash", e.ContentHash)
	}
	if e.ToolCallID != "toolu_42" || e.Model != "gemini-test" || e.ToolName != "edit_file" || e.BypassKind != "SKIP_TDD_RED_LOCK" {
		t.Fatalf("unexpected metadata: %+v", e)
	}
	if len(e.Evaluated) != 2 {
		t.Fatalf("Evaluated len = %d, want 2 (%+v)", len(e.Evaluated), e.Evaluated)
	}
	for _, ev := range e.Evaluated {
		if ev.LatencyUS < 0 {
			t.Fatalf("negative LatencyUS: %+v", ev)
		}
	}
	if strings.TrimSpace(e.Summary) == "" {
		t.Fatal("expected non-empty human-readable Summary")
	}
}

func TestNormalizeEntryLegacyV1(t *testing.T) {
	legacy := ports.TelemetryEntry{
		TS:       "2026-12-20T00:00:00Z",
		Repo:     "/work/orchestrAR",
		Rule:     "line_budget",
		Decision: domain.DecisionDeny,
		Reason:   "file too long",
	}
	norm := NormalizeEntry(legacy)
	if norm.Folder == "" {
		t.Fatalf("expected derived Folder, got empty")
	}
	if norm.HookKind == "" {
		t.Fatalf("expected inferred HookKind, got empty")
	}
	if !strings.Contains(norm.Summary, "line_budget") {
		t.Fatalf("expected Summary to mention rule, got %q", norm.Summary)
	}
}

func TestFilterEntriesMultiAxis(t *testing.T) {
	entries := []ports.TelemetryEntry{
		{
			Repo:           "/work/orchestrAR",
			Folder:         "internal/core/app",
			ConversationID: "conv-100",
			Decision:       domain.DecisionDeny,
			Rule:           "line_budget",
			Evaluated:      []ports.HarnessEval{{Name: "line_budget", Decision: domain.DecisionDeny}},
		},
		{
			Repo:           "/work/orchestrAR",
			Folder:         "cmd/orchestrar",
			ConversationID: "conv-200",
			Decision:       domain.DecisionAllow,
			Rule:           "",
			Evaluated:      []ports.HarnessEval{{Name: "arch_layers", Decision: domain.DecisionAllow}},
		},
		{
			Repo:           "/work/other",
			Folder:         "internal/core/domain",
			ConversationID: "conv-101",
			Decision:       domain.DecisionAllow,
			Rule:           "",
		},
	}

	got := FilterEntries(entries, EventFilter{Repo: "orchestrAR", Folder: "internal/core", Session: "conv-1"})
	if len(got) != 1 || got[0].ConversationID != "conv-100" {
		t.Fatalf("multi-axis filter got %+v", got)
	}

	byRule := FilterEntries(entries, EventFilter{Rule: "arch_layers"})
	if len(byRule) != 1 || byRule[0].ConversationID != "conv-200" {
		t.Fatalf("rule filter via Evaluated got %+v", byRule)
	}

	byDecision := FilterEntries(entries, EventFilter{Decision: "deny", Limit: 1})
	if len(byDecision) != 1 || byDecision[0].Rule != "line_budget" {
		t.Fatalf("decision filter got %+v", byDecision)
	}
}

func TestComputeEfficacyMetrics(t *testing.T) {
	entries := []ports.TelemetryEntry{
		{
			SchemaVersion:  2,
			HookKind:       "pre_write",
			Repo:           "/work/orchestrAR",
			Folder:         "pkg",
			ConversationID: "conv1",
			StepIdx:        1,
			Target:         "pkg/a.go",
			Decision:       domain.DecisionDeny,
			Rule:           "line_budget",
			LatencyMS:      0.5,
			Evaluated: []ports.HarnessEval{
				{Name: "line_budget", Decision: domain.DecisionDeny, LatencyUS: 120},
				{Name: "arch_layers", Decision: domain.DecisionAllow, LatencyUS: 40},
			},
		},
		{
			SchemaVersion:  2,
			HookKind:       "pre_write",
			Repo:           "/work/orchestrAR",
			Folder:         "pkg",
			ConversationID: "conv1",
			StepIdx:        2,
			Target:         "pkg/a.go",
			Decision:       domain.DecisionAllow,
			LatencyMS:      0.3,
			BypassKind:     "SKIP_TDD_RED_LOCK",
			Evaluated: []ports.HarnessEval{
				{Name: "line_budget", Decision: domain.DecisionAllow, LatencyUS: 80},
				{Name: "arch_layers", Decision: domain.DecisionAllow, LatencyUS: 30},
			},
		},
		{
			SchemaVersion:  2,
			HookKind:       "pre_command",
			Repo:           "/work/orchestrAR",
			Folder:         ".",
			ConversationID: "conv1",
			StepIdx:        3,
			Target:         "git commit --no-verify",
			Decision:       domain.DecisionDeny,
			Rule:           "shell_safety",
			LatencyMS:      0.4,
			Evaluated:      []ports.HarnessEval{{Name: "shell_safety", Decision: domain.DecisionDeny, LatencyUS: 90}},
		},
		{
			SchemaVersion:  2,
			HookKind:       "pre_command",
			Repo:           "/work/orchestrAR",
			Folder:         ".",
			ConversationID: "conv1",
			StepIdx:        4,
			Target:         "git commit --no-verify",
			Decision:       domain.DecisionDeny,
			Rule:           "shell_safety",
			LatencyMS:      0.4,
			Evaluated:      []ports.HarnessEval{{Name: "shell_safety", Decision: domain.DecisionDeny, LatencyUS: 95}},
		},
		{
			SchemaVersion:  2,
			HookKind:       "pre_write",
			Repo:           "/work/orchestrAR",
			Folder:         "pkg",
			ConversationID: "conv1",
			StepIdx:        5,
			Target:         "pkg/b.go",
			Decision:       domain.DecisionDeny,
			Rule:           "tdd_red_lock",
			LatencyMS:      0.2,
			ToolMissing:    "ruff",
		},
		{
			SchemaVersion:  2,
			HookKind:       "pre_write",
			Repo:           "/work/orchestrAR",
			Folder:         "pkg",
			ConversationID: "conv1",
			StepIdx:        6,
			Target:         "pkg/c.ts",
			Decision:       domain.DecisionDeny,
			Rule:           "line_budget",
			LatencyMS:      0.2,
			ToolMissing:    "biome",
		},
		{
			SchemaVersion:  2,
			HookKind:       "cli_audit",
			Repo:           "/work/orchestrAR",
			Folder:         ".",
			ConversationID: "_cli",
			Rule:           "unlock_lease",
			Decision:       domain.DecisionAllow,
			BypassKind:     "unlock_lease",
		},
	}

	rep := ComputeEfficacy(entries, []string{"line_budget", "arch_layers", "shell_safety", "silent_harness", "tdd_red_lock"})
	if rep.DenyEpisodes < 1 || rep.RecoveredCount < 1 {
		t.Fatalf("expected recovered deny episode, got episodes=%d recovered=%d", rep.DenyEpisodes, rep.RecoveredCount)
	}
	if rep.LoopCount < 1 || rep.FrictionRatePct <= 0 {
		t.Fatalf("expected loop detected, got loops=%d friction=%.1f", rep.LoopCount, rep.FrictionRatePct)
	}
	if rep.OverrideCount != 2 {
		t.Fatalf("OverrideCount = %d, want 2", rep.OverrideCount)
	}
	if rep.P0SecuritySaves != 2 {
		t.Fatalf("P0SecuritySaves = %d, want 2", rep.P0SecuritySaves)
	}
	if rep.P1CorrectnessSaves != 1 {
		t.Fatalf("P1CorrectnessSaves = %d, want 1", rep.P1CorrectnessSaves)
	}
	if rep.P2HygieneHits != 2 {
		t.Fatalf("P2HygieneHits = %d, want 2", rep.P2HygieneHits)
	}

	statusByName := map[string]string{}
	for _, h := range rep.Liveness {
		statusByName[h.Name] = h.Status
	}
	if statusByName["line_budget"] != "ACTIVE" {
		t.Fatalf("line_budget status = %q, want ACTIVE", statusByName["line_budget"])
	}
	if statusByName["arch_layers"] != "GUARDING" {
		t.Fatalf("arch_layers status = %q, want GUARDING", statusByName["arch_layers"])
	}
	if statusByName["silent_harness"] != "SILENT" {
		t.Fatalf("silent_harness status = %q, want SILENT", statusByName["silent_harness"])
	}
	if statusByName["tdd_red_lock"] != "ACTIVE" {
		t.Fatalf("tdd_red_lock status = %q, want ACTIVE (must not be degraded by missing ruff)", statusByName["tdd_red_lock"])
	}
	if statusByName["python:ruff"] != "DEGRADED" {
		t.Fatalf("python:ruff status = %q, want DEGRADED", statusByName["python:ruff"])
	}
	if statusByName["typescript:biome"] != "DEGRADED" {
		t.Fatalf("typescript:biome status = %q, want DEGRADED", statusByName["typescript:biome"])
	}

	if len(rep.ByRepo) == 0 || len(rep.ByFolder) == 0 || len(rep.BySession) == 0 {
		t.Fatalf("expected multi-axis buckets populated: repo=%d folder=%d session=%d",
			len(rep.ByRepo), len(rep.ByFolder), len(rep.BySession))
	}
}
