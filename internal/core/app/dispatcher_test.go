package app

import (
	"context"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

type stubHarness struct {
	name     string
	kind     domain.EventKind
	decision domain.Decision
}

func (s stubHarness) Name() string                     { return s.name }
func (s stubHarness) Supports(k domain.EventKind) bool { return k == s.kind }
func (s stubHarness) Evaluate(context.Context, domain.Event) domain.Decision {
	return s.decision
}

type stubSink struct {
	entries []ports.TelemetryEntry
}

func (s *stubSink) Record(entry ports.TelemetryEntry) error {
	s.entries = append(s.entries, entry)
	return nil
}

func TestDispatcherPrecedenceAndTelemetry(t *testing.T) {
	sink := &stubSink{}
	d := NewDispatcher([]ports.Harness{
		stubHarness{name: "h1", kind: domain.EventPreWrite, decision: domain.WarnDecision("h1", "warn msg")},
		stubHarness{name: "h2", kind: domain.EventPreWrite, decision: domain.DenyDecision("h2", "deny msg")},
		stubHarness{name: "h3", kind: domain.EventPreCommand, decision: domain.ForceAskDecision("h3", "ignored")},
	}, nil, sink)

	got := d.Evaluate(context.Background(), domain.Event{
		Kind:           domain.EventPreWrite,
		Mode:           domain.ModeHook,
		CWD:            "/tmp/repo",
		ConversationID: "conv-1",
		StepIdx:        3,
	})

	if got.Kind != domain.DecisionDeny || got.Rule != "h2" {
		t.Fatalf("got (%s, %s), want (deny, h2)", got.Kind, got.Rule)
	}
	if len(sink.entries) != 1 {
		t.Fatalf("expected 1 telemetry entry, got %d", len(sink.entries))
	}
	if sink.entries[0].ConversationID != "conv-1" || sink.entries[0].StepIdx != 3 || sink.entries[0].Repo != "/tmp/repo" {
		t.Fatalf("unexpected telemetry metadata: %+v", sink.entries[0])
	}

	// ModeCheck should not pollute hook telemetry.
	_ = d.Evaluate(context.Background(), domain.Event{
		Kind: domain.EventCheck,
		Mode: domain.ModeCheck,
		CWD:  "/tmp/repo",
	})
	if len(sink.entries) != 1 {
		t.Fatalf("expected ModeCheck not to record telemetry, got %d entries", len(sink.entries))
	}
}
