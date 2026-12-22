package report

import (
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const maxNotableEvents = 10

// BlockedEvent describes a non-allow governance hit for human inspection.
type BlockedEvent struct {
	TS       string
	StepIdx  int
	Rule     string
	Decision string
	Reason   string
}

// RuleStat summarizes hits for a single governance rule.
type RuleStat struct {
	Rule  string
	Count int
}

// ReportData combines native transcript token spend with orchestrAR hook telemetry.
type ReportData struct {
	GeneratedAt     string
	RepoRoot        string
	ConversationID  string
	Transcript      TranscriptSummary
	TotalHookEvents int
	AllowCount      int
	DenyCount       int
	ForceAskCount   int
	WarnCount       int
	P50MS           float64
	P95MS           float64
	MaxMS           float64
	RuleCounts      map[string]int
	MissingTools    []string
	NotableEvents   []BlockedEvent
	QuotaJSON       string
}

// SortedRules returns rule hit counts ordered descending by count then rule name.
func (d ReportData) SortedRules() []RuleStat {
	out := make([]RuleStat, 0, len(d.RuleCounts))
	for r, c := range d.RuleCounts {
		out = append(out, RuleStat{Rule: r, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Rule < out[j].Rule
	})
	return out
}

// BuildReport builds a ReportData joining Antigravity transcript.jsonl and $PLUGIN_DATA/events.jsonl.
func BuildReport(cwd, dataDir, convID, transcriptPath string, includeQuota bool) (ReportData, error) {
	repoRoot := config.ResolveRepoRoot(cwd)
	resolvedPath, resolvedConv := ResolveTranscriptPath(cwd, dataDir, convID, transcriptPath)

	rep := ReportData{
		GeneratedAt:    time.Now().UTC().Format(time.RFC3339),
		RepoRoot:       repoRoot,
		ConversationID: resolvedConv,
		RuleCounts:     map[string]int{},
	}

	if resolvedPath != "" {
		summary, err := ParseTranscript(resolvedPath)
		if err != nil && strings.TrimSpace(transcriptPath) != "" {
			return rep, fmt.Errorf("parse transcript: %w", err)
		}
		if err == nil {
			rep.Transcript = summary
			if rep.ConversationID == "" {
				rep.ConversationID = summary.ConversationID
			}
		}
	}

	events, err := telemetry.ReadEvents(telemetry.EventsPath(dataDir))
	if err != nil {
		return rep, fmt.Errorf("read events: %w", err)
	}
	filtered := filterEvents(events, rep.ConversationID, repoRoot)
	summarizeEvents(&rep, filtered)

	if includeQuota {
		rep.QuotaJSON = fetchAgyUsageJSON()
	}
	return rep, nil
}

func filterEvents(events []ports.TelemetryEntry, convID, repoRoot string) []ports.TelemetryEntry {
	var out []ports.TelemetryEntry
	for _, e := range events {
		if convID != "" {
			if e.ConversationID == convID {
				out = append(out, e)
			}
			continue
		}
		if repoRoot != "" && e.Repo == repoRoot {
			out = append(out, e)
		}
	}
	return out
}

func summarizeEvents(rep *ReportData, events []ports.TelemetryEntry) {
	rep.TotalHookEvents = len(events)
	if len(events) == 0 {
		return
	}
	latencies := make([]float64, 0, len(events))
	missingSeen := map[string]bool{}

	for _, e := range events {
		latencies = append(latencies, e.LatencyMS)
		switch e.Decision {
		case domain.DecisionAllow:
			rep.AllowCount++
		case domain.DecisionDeny:
			rep.DenyCount++
		case domain.DecisionForceAsk:
			rep.ForceAskCount++
		case domain.DecisionWarn:
			rep.WarnCount++
		}
		if e.Rule != "" {
			rep.RuleCounts[e.Rule]++
		}
		if e.ToolMissing != "" && !missingSeen[e.ToolMissing] {
			missingSeen[e.ToolMissing] = true
			rep.MissingTools = append(rep.MissingTools, e.ToolMissing)
		}
		if e.Decision != domain.DecisionAllow {
			rep.NotableEvents = append(rep.NotableEvents, BlockedEvent{
				TS:       e.TS,
				StepIdx:  e.StepIdx,
				Rule:     e.Rule,
				Decision: string(e.Decision),
				Reason:   e.Reason,
			})
		}
	}

	sort.Strings(rep.MissingTools)
	sort.Float64s(latencies)
	rep.P50MS = percentile(latencies, 0.50)
	rep.P95MS = percentile(latencies, 0.95)
	rep.MaxMS = latencies[len(latencies)-1]

	if len(rep.NotableEvents) > maxNotableEvents {
		rep.NotableEvents = rep.NotableEvents[len(rep.NotableEvents)-maxNotableEvents:]
	}
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func fetchAgyUsageJSON() string {
	agyBin := config.FindToolBinary("agy")
	if agyBin == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, agyBin, "usage", "--json").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// RenderMarkdown writes a human-readable Markdown report to w.
func RenderMarkdown(w io.Writer, d ReportData) error {
	conv := d.ConversationID
	if conv == "" {
		conv = "(all / repo-scoped)"
	}
	_, _ = fmt.Fprintf(w, "# orchestrAR Session Report\n\n")
	_, _ = fmt.Fprintf(w, "- **Repo:** `%s`\n", d.RepoRoot)
	_, _ = fmt.Fprintf(w, "- **Conversation:** `%s`\n", conv)
	_, _ = fmt.Fprintf(w, "- **Generated:** `%s`\n\n", d.GeneratedAt)

	_, _ = fmt.Fprintf(w, "## Token Spend (Native Transcript)\n\n")
	if d.Transcript.Path == "" || d.Transcript.ModelTurns == 0 {
		_, _ = fmt.Fprintf(w, "_No native transcript token entries found._\n\n")
	} else {
		_, _ = fmt.Fprintf(w, "- **Transcript:** `%s`\n", d.Transcript.Path)
		_, _ = fmt.Fprintf(w, "- **Turns:** %d model turns (%d total steps)\n", d.Transcript.ModelTurns, d.Transcript.TotalSteps)
		_, _ = fmt.Fprintf(w, "- **Total Tokens:** %d (`input=%d`, `cache_read=%d`, `output=%d`, **cache hit=%.1f%%**)\n\n",
			d.Transcript.TotalTokens, d.Transcript.InputTokens, d.Transcript.CacheReadTokens, d.Transcript.OutputTokens, d.Transcript.CacheHitPct)
		_, _ = fmt.Fprintf(w, "| Model | Turns | Input | Cache Read | Output | Total |\n")
		_, _ = fmt.Fprintf(w, "| :--- | ---: | ---: | ---: | ---: | ---: |\n")
		for _, m := range d.Transcript.Models {
			_, _ = fmt.Fprintf(w, "| `%s` | %d | %d | %d | %d | %d |\n",
				m.Model, m.Turns, m.InputTokens, m.CacheReadTokens, m.OutputTokens, m.TotalTokens)
		}
		_, _ = fmt.Fprintln(w)
	}

	_, _ = fmt.Fprintf(w, "## Governance Gates\n\n")
	_, _ = fmt.Fprintf(w, "- **Events:** %d (`allow=%d`, `deny=%d`, `force_ask=%d`, `warn=%d`)\n",
		d.TotalHookEvents, d.AllowCount, d.DenyCount, d.ForceAskCount, d.WarnCount)
	_, _ = fmt.Fprintf(w, "- **Hook Latency:** `p50=%.3fms`, `p95=%.3fms`, `max=%.3fms`\n",
		d.P50MS, d.P95MS, d.MaxMS)
	if len(d.MissingTools) > 0 {
		_, _ = fmt.Fprintf(w, "- **Missing Optional Tools:** `%s`\n", strings.Join(d.MissingTools, "`, `"))
	}
	_, _ = fmt.Fprintln(w)

	if rules := d.SortedRules(); len(rules) > 0 {
		_, _ = fmt.Fprintf(w, "| Rule | Hits |\n| :--- | ---: |\n")
		for _, r := range rules {
			_, _ = fmt.Fprintf(w, "| `%s` | %d |\n", r.Rule, r.Count)
		}
		_, _ = fmt.Fprintln(w)
	}

	if len(d.NotableEvents) > 0 {
		_, _ = fmt.Fprintf(w, "### Recent Non-Allow Hits\n\n")
		for _, ev := range d.NotableEvents {
			_, _ = fmt.Fprintf(w, "- `[%s]` step `%d` **%s** (`%s`): %s\n", ev.TS, ev.StepIdx, ev.Decision, ev.Rule, ev.Reason)
		}
		_, _ = fmt.Fprintln(w)
	}

	if d.QuotaJSON != "" {
		_, _ = fmt.Fprintf(w, "## Account Quota (`agy usage --json`)\n\n```json\n%s\n```\n", d.QuotaJSON)
	}
	return nil
}
