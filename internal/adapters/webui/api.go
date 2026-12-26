package webui

import (
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const defaultEventLimit = 200

// Facets lists all distinct filter choices across the full telemetry store.
type Facets struct {
	Repos    []string `json:"repos"`
	Folders  []string `json:"folders"`
	Sessions []string `json:"sessions"`
	Rules    []string `json:"rules"`
}

// EventDTO is the human-readable JSON representation of a telemetry entry for the web dashboard.
type EventDTO struct {
	TS             string              `json:"ts"`
	ShortTS        string              `json:"short_ts"`
	Repo           string              `json:"repo"`
	RepoShort      string              `json:"repo_short"`
	Folder         string              `json:"folder"`
	ConversationID string              `json:"conversation_id"`
	SessionShort   string              `json:"session_short"`
	StepIdx        int                 `json:"step_idx"`
	ToolCallID     string              `json:"tool_call_id,omitempty"`
	Model          string              `json:"model,omitempty"`
	ToolName       string              `json:"tool_name,omitempty"`
	HookKind       string              `json:"hook_kind"`
	Target         string              `json:"target,omitempty"`
	LinesDelta     int                 `json:"lines_delta,omitempty"`
	Decision       string              `json:"decision"`
	Rule           string              `json:"rule,omitempty"`
	Reason         string              `json:"reason,omitempty"`
	Summary        string              `json:"summary"`
	BypassKind     string              `json:"bypass_kind,omitempty"`
	LatencyMS      float64             `json:"latency_ms"`
	Evaluated      []ports.HarnessEval `json:"eval,omitempty"`
}

// SnapshotResponse is returned by /api/snapshot and pushed over /api/stream SSE frames.
type SnapshotResponse struct {
	GeneratedAt string             `json:"generated_at"`
	RepoRoot    string             `json:"repo_root"`
	Policy      PolicyDTO          `json:"policy"`
	Facets      Facets             `json:"facets"`
	Efficacy    app.EfficacyReport `json:"efficacy"`
	Series      []TimeBucket       `json:"series"`
	Events      []EventDTO         `json:"events"`
	TotalAll    int                `json:"total_all"`
}

func parseQueryFilter(q url.Values) (app.EventFilter, string, int) {
	limit := defaultEventLimit
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}
	return app.EventFilter{
		Repo:     strings.TrimSpace(q.Get("repo")),
		Folder:   strings.TrimSpace(q.Get("folder")),
		Session:  strings.TrimSpace(q.Get("session")),
		Decision: strings.TrimSpace(q.Get("decision")),
		Rule:     strings.TrimSpace(q.Get("rule")),
	}, strings.ToLower(strings.TrimSpace(q.Get("q"))), limit
}

// BuildSnapshot constructs a multi-axis filtered dashboard payload from incremental telemetry.
func BuildSnapshot(cwd, dataDir string, q url.Values) SnapshotResponse {
	repoRoot := config.ResolveRepoRoot(cwd)
	resolvedData := config.ResolvePluginDataDir(dataDir)
	cfg, _, _ := config.Load(repoRoot)
	rawEntries, _ := telemetry.ReadIncremental(resolvedData)

	repoSet, folderSet, sessionSet, ruleSet := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	normalized := make([]ports.TelemetryEntry, 0, len(rawEntries))
	for _, r := range rawEntries {
		n := app.NormalizeEntry(r)
		normalized = append(normalized, n)
		if name := shortRepo(n.Repo); name != "-" {
			repoSet[name] = true
		}
		if n.Folder != "" {
			folderSet[n.Folder] = true
		}
		if n.ConversationID != "" {
			sessionSet[n.ConversationID] = true
		}
		for _, ev := range n.Evaluated {
			if ev.Name != "" {
				ruleSet[ev.Name] = true
			}
		}
		if n.Rule != "" {
			for _, part := range strings.Split(n.Rule, ",") {
				if t := strings.TrimSpace(part); t != "" {
					ruleSet[t] = true
				}
			}
		}
	}

	filter, searchQ, limit := parseQueryFilter(q)
	matched := app.FilterEntries(normalized, filter)
	if searchQ != "" {
		var searched []ports.TelemetryEntry
		for _, e := range matched {
			hay := strings.ToLower(fmt.Sprintf("%s %s %s %s %s %s %s", e.Repo, e.Folder, e.ConversationID, e.Target, e.Rule, e.Reason, e.Summary))
			if strings.Contains(hay, searchQ) {
				searched = append(searched, e)
			}
		}
		matched = searched
	}

	eff := app.ComputeEfficacy(matched, inspect.EnabledHarnessNames(cfg))
	series := buildSeries(matched)

	start := len(matched) - limit
	if start < 0 {
		start = 0
	}
	events := make([]EventDTO, 0, len(matched)-start)
	for i := len(matched) - 1; i >= start; i-- {
		events = append(events, toEventDTO(matched[i]))
	}

	return SnapshotResponse{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		RepoRoot:    repoRoot,
		Policy:      loadPolicyDTO(cfg, repoRoot, resolvedData),
		Facets: Facets{
			Repos:    sortedKeys(repoSet),
			Folders:  sortedKeys(folderSet),
			Sessions: sortedKeys(sessionSet),
			Rules:    sortedKeys(ruleSet),
		},
		Efficacy: eff,
		Series:   series,
		Events:   events,
		TotalAll: len(normalized),
	}
}

func toEventDTO(e ports.TelemetryEntry) EventDTO {
	shortTS := e.TS
	if len(shortTS) >= 19 {
		shortTS = shortTS[11:19]
	}
	sesShort := e.ConversationID
	if sesShort == "" {
		sesShort = "-"
	} else if len(sesShort) > 8 {
		sesShort = sesShort[:8]
	}
	return EventDTO{
		TS:             e.TS,
		ShortTS:        shortTS,
		Repo:           e.Repo,
		RepoShort:      shortRepo(e.Repo),
		Folder:         e.Folder,
		ConversationID: e.ConversationID,
		SessionShort:   sesShort,
		StepIdx:        e.StepIdx,
		ToolCallID:     e.ToolCallID,
		Model:          e.Model,
		ToolName:       e.ToolName,
		HookKind:       e.HookKind,
		Target:         e.Target,
		LinesDelta:     e.LinesDelta,
		Decision:       string(e.Decision),
		Rule:           e.Rule,
		Reason:         e.Reason,
		Summary:        e.Summary,
		BypassKind:     e.BypassKind,
		LatencyMS:      e.LatencyMS,
		Evaluated:      e.Evaluated,
	}
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func shortRepo(repo string) string {
	if strings.TrimSpace(repo) == "" {
		return "-"
	}
	return filepath.Base(filepath.ToSlash(repo))
}
