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
	var evals []ports.HarnessEval

	for _, h := range d.harnesses {
		if h.Supports(ev.Kind) {
			t0 := time.Now()
			res := h.Evaluate(ctx, ev)
			us := time.Since(t0).Microseconds()
			results = append(results, res)
			evals = append(evals, ports.HarnessEval{
				Name:      h.Name(),
				Decision:  res.Kind,
				LatencyUS: us,
			})
		}
	}

	if ev.VirtualFile != nil && (ev.Kind == domain.EventPreWrite || ev.Kind == domain.EventCheck) {
		for _, lang := range d.languages {
			t0 := time.Now()
			res := lang.PreWrite(ctx, *ev.VirtualFile, ev.Mode)
			us := time.Since(t0).Microseconds()
			results = append(results, res)
			if res.Kind != domain.DecisionAllow || res.ToolMissing != "" || res.Rule != "" {
				evals = append(evals, ports.HarnessEval{
					Name:      nonEmptyOr(res.Rule, lang.Name()),
					Decision:  res.Kind,
					LatencyUS: us,
				})
			}
		}
	}

	merged := domain.MergeDecisions(results)
	merged.LatencyMS = float64(time.Since(start).Microseconds()) / 1000.0

	if d.sink != nil && ev.Mode == domain.ModeHook {
		_ = d.sink.Record(buildTelemetryEntry(ev, merged, evals))
	}
	return merged
}

func buildTelemetryEntry(ev domain.Event, merged domain.Decision, evals []ports.HarnessEval) ports.TelemetryEntry {
	filePath := ""
	linesDelta := 0
	contentHash := ""
	if ev.VirtualFile != nil {
		filePath = ev.VirtualFile.Path
		if ev.VirtualFile.Exists {
			linesDelta = ev.VirtualFile.ProspectiveLines - ev.VirtualFile.ExistingLines
		} else {
			linesDelta = ev.VirtualFile.ProspectiveLines
		}
		contentHash = domain.ShortHash(ev.VirtualFile.Content)
	}

	repo, folder, relTarget := domain.DeriveRepoFolderTarget(ev.RepoRoot, ev.CWD, filePath)
	target := relTarget
	if target == "" && ev.Command != "" {
		target = domain.SanitizeCommand(ev.Command)
	}

	entry := ports.TelemetryEntry{
		SchemaVersion:  ports.TelemetrySchemaVersion,
		TS:             time.Now().UTC().Format(time.RFC3339Nano),
		HookKind:       string(ev.Kind),
		Repo:           repo,
		Folder:         folder,
		ConversationID: ev.ConversationID,
		SessionTitle:   ev.SessionTitle,
		Provider:       ev.Provider,
		StepIdx:        ev.StepIdx,
		ToolCallID:     ev.ToolCallID,
		Model:          ev.ModelName,
		ToolName:       ev.ToolName,
		Target:         target,
		LinesDelta:     linesDelta,
		ContentHash:    contentHash,
		Rule:           merged.Rule,
		Decision:       merged.Kind,
		Reason:         merged.Reason,
		LatencyMS:      merged.LatencyMS,
		ToolMissing:    merged.ToolMissing,
		BypassKind:     ev.BypassKind,
		Evaluated:      evals,
	}
	entry.Summary = BuildSummary(entry)
	return entry
}
