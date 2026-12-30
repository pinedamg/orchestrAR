package inspect

import (
	"fmt"
	"io"
	"sort"

	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const tailEventsLimit = 5

// Metrics reads events.jsonl and renders decision totals, latency percentiles,
// distinct repos, and the latest 5 events.
func Metrics(dataDir string, out io.Writer) int {
	path := telemetry.EventsPath(dataDir)
	entries, err := telemetry.ReadIncremental(dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(out, "metrics error: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(out, "orchestrAR Metrics (%s)\n", path)
	if len(entries) == 0 {
		_, _ = fmt.Fprintf(out, "  events: 0\n")
		return 0
	}

	counts := map[domain.DecisionKind]int{}
	repos := map[string]bool{}
	lats := make([]float64, 0, len(entries))
	for _, e := range entries {
		counts[e.Decision]++
		if e.Repo != "" {
			repos[e.Repo] = true
		}
		lats = append(lats, e.LatencyMS)
	}
	sort.Float64s(lats)
	minLat, medLat, maxLat := lats[0], lats[len(lats)/2], lats[len(lats)-1]

	_, _ = fmt.Fprintf(out, "  total_events:   %d\n", len(entries))
	_, _ = fmt.Fprintf(out, "  decisions:      allow=%d deny=%d force_ask=%d warn=%d\n",
		counts[domain.DecisionAllow], counts[domain.DecisionDeny],
		counts[domain.DecisionForceAsk], counts[domain.DecisionWarn])
	_, _ = fmt.Fprintf(out, "  latency_ms:     min=%.3f med=%.3f max=%.3f\n", minLat, medLat, maxLat)
	_, _ = fmt.Fprintf(out, "  distinct_repos: %d\n", len(repos))

	start := len(entries) - tailEventsLimit
	if start < 0 {
		start = 0
	}
	_, _ = fmt.Fprintf(out, "  last_%d_events:\n", len(entries)-start)
	for _, e := range entries[start:] {
		printTailEvent(out, e)
	}
	return 0
}

func printTailEvent(out io.Writer, e ports.TelemetryEntry) {
	norm := app.NormalizeEntry(e)
	rule := norm.Rule
	if rule == "" {
		rule = "-"
	}
	repo := norm.Repo
	if repo == "" {
		repo = "-"
	}
	_, _ = fmt.Fprintf(out, "    - %s | %s | rule=%s | %.3fms | repo=%s | %s\n",
		norm.TS, norm.Decision, rule, norm.LatencyMS, repo, norm.Summary)
}
