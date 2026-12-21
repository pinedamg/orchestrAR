package app

import (
	"context"
	"time"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

// Dispatcher aggregates decisions across registered harnesses and language adapters
// using strict precedence (deny > force_ask > warn > allow).
type Dispatcher struct {
	harnesses []ports.Harness
	languages []ports.LanguageAdapter
	sink      ports.EventSink
}

// NewDispatcher constructs a governance Dispatcher.
func NewDispatcher(harnesses []ports.Harness, languages []ports.LanguageAdapter, sink ports.EventSink) *Dispatcher {
	return &Dispatcher{
		harnesses: harnesses,
		languages: languages,
		sink:      sink,
	}
}

// Evaluate runs all applicable harnesses and language adapters for the event.
func (d *Dispatcher) Evaluate(ctx context.Context, ev domain.Event) domain.Decision {
	start := time.Now()
	var results []domain.Decision

	for _, h := range d.harnesses {
		if h.Supports(ev.Kind) {
			results = append(results, h.Evaluate(ctx, ev))
		}
	}

	if ev.VirtualFile != nil && (ev.Kind == domain.EventPreWrite || ev.Kind == domain.EventCheck) {
		for _, lang := range d.languages {
			results = append(results, lang.PreWrite(ctx, *ev.VirtualFile, ev.Mode))
		}
	}

	merged := domain.MergeDecisions(results)
	merged.LatencyMS = float64(time.Since(start).Microseconds()) / 1000.0

	if d.sink != nil && ev.Mode == domain.ModeHook {
		_ = d.sink.Record(ports.TelemetryEntry{
			TS:             time.Now().UTC().Format(time.RFC3339Nano),
			Repo:           ev.CWD,
			ConversationID: ev.ConversationID,
			StepIdx:        ev.StepIdx,
			Rule:           merged.Rule,
			Decision:       merged.Kind,
			Reason:         merged.Reason,
			LatencyMS:      merged.LatencyMS,
			ToolMissing:    merged.ToolMissing,
		})
	}
	return merged
}
