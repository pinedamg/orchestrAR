package app

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

// EventFilter narrows telemetry entries across repo, folder, session, decision, and rule axes.
type EventFilter struct {
	Repo     string
	Folder   string
	Session  string
	Provider string
	Decision string
	Rule     string
	Limit    int
}

// HarnessLiveness summarizes whether a configured guardrail actually ran and intervened.
type HarnessLiveness struct {
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	Evaluated  int     `json:"evaluated"`
	Hits       int     `json:"hits"`
	P50US      int64   `json:"p50_us"`
	LastSeenTS string  `json:"last_seen_ts,omitempty"`
	HitRatePct float64 `json:"hit_rate_pct"`
}

// BucketStat aggregates event counts and interventions for a repo, folder, or session axis.
type BucketStat struct {
	Key      string `json:"key"`
	Label    string `json:"label,omitempty"`
	Total    int    `json:"total"`
	Allow    int    `json:"allow"`
	Deny     int    `json:"deny"`
	ForceAsk int    `json:"force_ask"`
	Warn     int    `json:"warn"`
}

// EfficacyReport quantifies guardrail value, self-correction, friction, and multi-axis activity.
type EfficacyReport struct {
	TotalEvents        int               `json:"total_events"`
	AllowCount         int               `json:"allow_count"`
	DenyCount          int               `json:"deny_count"`
	ForceAskCount      int               `json:"force_ask_count"`
	WarnCount          int               `json:"warn_count"`
	P50MS              float64           `json:"p50_ms"`
	P95MS              float64           `json:"p95_ms"`
	MaxMS              float64           `json:"max_ms"`
	DenyEpisodes       int               `json:"deny_episodes"`
	RecoveredCount     int               `json:"recovered_count"`
	RecoveryRatePct    float64           `json:"recovery_rate_pct"`
	LoopCount          int               `json:"loop_count"`
	FrictionRatePct    float64           `json:"friction_rate_pct"`
	OverrideCount      int               `json:"override_count"`
	OverrideRatePct    float64           `json:"override_rate_pct"`
	P0SecuritySaves    int               `json:"p0_security_saves"`
	P1CorrectnessSaves int               `json:"p1_correctness_saves"`
	P2HygieneHits      int               `json:"p2_hygiene_hits"`
	Liveness           []HarnessLiveness `json:"liveness"`
	ByRepo             []BucketStat      `json:"by_repo"`
	ByFolder           []BucketStat      `json:"by_folder"`
	BySession          []BucketStat      `json:"by_session"`
	ByProvider         []BucketStat      `json:"by_provider"`
}

// FilterEntries returns normalized entries matching all populated fields in filter.
// When Limit > 0, the most recent Limit matching entries are returned.
func FilterEntries(entries []ports.TelemetryEntry, filter EventFilter) []ports.TelemetryEntry {
	repoF := strings.ToLower(strings.TrimSpace(filter.Repo))
	folderF := strings.ToLower(strings.Trim(filepath.ToSlash(strings.TrimSpace(filter.Folder)), "/"))
	sessionF := strings.ToLower(strings.TrimSpace(filter.Session))
	providerF := normalizeProviderAlias(filter.Provider)
	decF := strings.ToLower(strings.TrimSpace(filter.Decision))
	ruleF := strings.ToLower(strings.TrimSpace(filter.Rule))

	var out []ports.TelemetryEntry
	for _, raw := range entries {
		e := NormalizeEntry(raw)
		if repoF != "" && !matchesRepo(e.Repo, repoF) {
			continue
		}
		if folderF != "" && !matchesFolder(e.Folder, folderF) {
			continue
		}
		if sessionF != "" && !matchesSession(e, sessionF) {
			continue
		}
		if providerF != "" && normalizeProviderAlias(e.Provider) != providerF {
			continue
		}
		if decF != "" && strings.ToLower(string(e.Decision)) != decF {
			continue
		}
		if ruleF != "" && !matchesRule(e, ruleF) {
			continue
		}
		out = append(out, e)
	}
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = out[len(out)-filter.Limit:]
	}
	return out
}

// ComputeEfficacy calculates deterministic value, friction, liveness, and breakdown metrics.
func ComputeEfficacy(entries []ports.TelemetryEntry, enabledHarnesses []string) EfficacyReport {
	rep := EfficacyReport{TotalEvents: len(entries)}
	if len(entries) == 0 {
		rep.Liveness = buildLiveness(nil, enabledHarnesses)
		return rep
	}

	lats := make([]float64, 0, len(entries))
	accMap := map[string]*livenessAcc{}
	repoBuckets := map[string]*BucketStat{}
	folderBuckets := map[string]*BucketStat{}
	sessionBuckets := map[string]*BucketStat{}
	providerBuckets := map[string]*BucketStat{}

	// Track per-(session, target) deny episodes for recovery and loop detection.
	type epState struct {
		rule     string
		step     int
		count    int
		looped   bool
		resolved bool
	}
	pending := map[string]*epState{}

	for _, raw := range entries {
		e := NormalizeEntry(raw)
		lats = append(lats, e.LatencyMS)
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

		if e.BypassKind != "" || e.HookKind == string(domain.EventCLIAudit) {
			rep.OverrideCount++
		}
		if e.Decision == domain.DecisionDeny || e.Decision == domain.DecisionForceAsk || e.Decision == domain.DecisionWarn {
			classifyRiskTier(e.Rule, &rep)
		}

		recordLiveness(accMap, e)
		addBucket(repoBuckets, RepoLabel(e.Repo), e.Decision)
		addBucket(folderBuckets, nonEmptyOr(e.Folder, "."), e.Decision)
		addBucket(providerBuckets, nonEmptyOr(e.Provider, "antigravity"), e.Decision)
		sesKey := nonEmptyOr(e.ConversationID, "unknown")
		addBucket(sessionBuckets, sesKey, e.Decision)
		if e.SessionTitle != "" {
			sessionBuckets[sesKey].Label = e.SessionTitle
		}

		key := e.ConversationID + "\x00" + e.Target
		if e.Decision == domain.DecisionDeny && e.Target != "" {
			st, exists := pending[key]
			if !exists || st.resolved || st.rule != primaryRule(e.Rule) {
				rep.DenyEpisodes++
				pending[key] = &epState{rule: primaryRule(e.Rule), step: e.StepIdx, count: 1}
			} else {
				st.count++
				st.step = e.StepIdx
				if st.count == 2 && !st.looped {
					st.looped = true
					rep.LoopCount++
				}
			}
		} else if e.Decision == domain.DecisionAllow && e.Target != "" {
			if st, exists := pending[key]; exists && !st.resolved {
				delta := e.StepIdx - st.step
				if e.StepIdx == 0 || st.step == 0 || (delta >= 0 && delta <= 3) {
					rep.RecoveredCount++
					st.resolved = true
				}
			}
		}
	}

	sort.Float64s(lats)
	rep.P50MS = PercentileFloat(lats, 50)
	rep.P95MS = PercentileFloat(lats, 95)
	rep.MaxMS = lats[len(lats)-1]

	if rep.DenyEpisodes > 0 {
		rep.RecoveryRatePct = float64(rep.RecoveredCount) / float64(rep.DenyEpisodes) * 100
		rep.FrictionRatePct = float64(rep.LoopCount) / float64(rep.DenyEpisodes) * 100
	}
	interventions := rep.DenyCount + rep.ForceAskCount + rep.WarnCount
	if interventions > 0 {
		rep.OverrideRatePct = float64(rep.OverrideCount) / float64(interventions) * 100
	}

	rep.Liveness = buildLiveness(accMap, enabledHarnesses)
	rep.ByRepo = sortBuckets(repoBuckets)
	rep.ByFolder = sortBuckets(folderBuckets)
	rep.BySession = sortBuckets(sessionBuckets)
	rep.ByProvider = sortBuckets(providerBuckets)
	return rep
}
