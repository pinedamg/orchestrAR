package app

import (
	"math"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

type livenessAcc struct {
	evaluated int
	hits      int
	degraded  bool
	latUS     []int64
	lastSeen  string
}

func matchesRepo(repo, filter string) bool {
	if repo == "" {
		return false
	}
	norm := strings.ToLower(filepath.ToSlash(repo))
	base := strings.ToLower(filepath.Base(norm))
	return base == filter || strings.Contains(norm, filter)
}

func matchesFolder(folder, filter string) bool {
	norm := strings.Trim(strings.ToLower(filepath.ToSlash(folder)), "/")
	if norm == "" {
		norm = "."
	}
	return norm == filter || strings.HasPrefix(norm, filter+"/")
}

func matchesRule(e ports.TelemetryEntry, filter string) bool {
	for _, r := range splitRules(e.Rule) {
		if strings.ToLower(r) == filter || strings.Contains(strings.ToLower(r), filter) {
			return true
		}
	}
	for _, ev := range e.Evaluated {
		if strings.ToLower(ev.Name) == filter || strings.Contains(strings.ToLower(ev.Name), filter) {
			return true
		}
	}
	return false
}

func splitRules(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func primaryRule(raw string) string {
	rules := splitRules(raw)
	if len(rules) == 0 {
		return ""
	}
	return rules[0]
}

func classifyRiskTier(rawRule string, rep *EfficacyReport) {
	r := primaryRule(rawRule)
	switch {
	case r == "shell_safety" || r == "anti_cheat_guard":
		rep.P0SecuritySaves++
	case r == "arch_layers" || r == "tdd_red_lock" || r == "stop_gate" || r == "bdd_spec_gate" || r == "semantic_breaker":
		rep.P1CorrectnessSaves++
	default:
		rep.P2HygieneHits++
	}
}

func recordLiveness(m map[string]*livenessAcc, e ports.TelemetryEntry) {
	seenEval := map[string]bool{}
	for _, ev := range e.Evaluated {
		if ev.Name == "" {
			continue
		}
		acc := getAcc(m, ev.Name)
		acc.evaluated++
		acc.latUS = append(acc.latUS, ev.LatencyUS)
		if ev.Decision != domain.DecisionAllow {
			acc.hits++
		}
		if e.TS > acc.lastSeen {
			acc.lastSeen = e.TS
		}
		seenEval[ev.Name] = true
	}
	for _, r := range splitRules(e.Rule) {
		acc := getAcc(m, r)
		if !seenEval[r] {
			acc.evaluated++
			if e.Decision != domain.DecisionAllow {
				acc.hits++
			}
			if e.TS > acc.lastSeen {
				acc.lastSeen = e.TS
			}
		}
	}
	if strings.TrimSpace(e.ToolMissing) != "" {
		for _, tool := range splitRules(e.ToolMissing) {
			owner := missingToolOwner(tool)
			acc := getAcc(m, owner)
			acc.degraded = true
			if !seenEval[owner] {
				acc.evaluated++
			}
			if e.TS > acc.lastSeen {
				acc.lastSeen = e.TS
			}
		}
	}
}

func missingToolOwner(tool string) string {
	t := strings.ToLower(strings.TrimSpace(tool))
	switch t {
	case "gofmt", "go":
		return "go:gofmt"
	case "ruff", "import-linter":
		return "python:ruff"
	case "ruby", "rubocop", "packwerk":
		return "ruby:rubocop"
	case "biome", "oxlint", "depcruise":
		return "typescript:biome"
	default:
		return "tool:" + t
	}
}

func getAcc(m map[string]*livenessAcc, name string) *livenessAcc {
	acc, ok := m[name]
	if !ok {
		acc = &livenessAcc{}
		m[name] = acc
	}
	return acc
}

func buildLiveness(m map[string]*livenessAcc, enabled []string) []HarnessLiveness {
	names := map[string]bool{}
	for _, n := range enabled {
		if n != "" {
			names[n] = true
		}
	}
	for n := range m {
		names[n] = true
	}
	out := make([]HarnessLiveness, 0, len(names))
	for name := range names {
		item := HarnessLiveness{Name: name, Status: "SILENT"}
		if acc, ok := m[name]; ok {
			item.Evaluated = acc.evaluated
			item.Hits = acc.hits
			item.LastSeenTS = acc.lastSeen
			if acc.evaluated > 0 {
				item.HitRatePct = float64(acc.hits) / float64(acc.evaluated) * 100
			}
			if len(acc.latUS) > 0 {
				sort.Slice(acc.latUS, func(i, j int) bool { return acc.latUS[i] < acc.latUS[j] })
				item.P50US = acc.latUS[len(acc.latUS)/2]
			}
			switch {
			case acc.degraded:
				item.Status = "DEGRADED"
			case acc.hits > 0:
				item.Status = "ACTIVE"
			case acc.evaluated > 0:
				item.Status = "GUARDING"
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Hits != out[j].Hits {
			return out[i].Hits > out[j].Hits
		}
		if out[i].Evaluated != out[j].Evaluated {
			return out[i].Evaluated > out[j].Evaluated
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func addBucket(m map[string]*BucketStat, key string, dec domain.DecisionKind) {
	b, ok := m[key]
	if !ok {
		b = &BucketStat{Key: key}
		m[key] = b
	}
	b.Total++
	switch dec {
	case domain.DecisionAllow:
		b.Allow++
	case domain.DecisionDeny:
		b.Deny++
	case domain.DecisionForceAsk:
		b.ForceAsk++
	case domain.DecisionWarn:
		b.Warn++
	}
}

func sortBuckets(m map[string]*BucketStat) []BucketStat {
	out := make([]BucketStat, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func repoLabel(repo string) string {
	if strings.TrimSpace(repo) == "" {
		return "unknown"
	}
	return filepath.Base(filepath.ToSlash(repo))
}

func percentileFloat(sorted []float64, pct float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(pct/100.0*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
