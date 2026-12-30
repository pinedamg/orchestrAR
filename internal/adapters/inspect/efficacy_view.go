package inspect

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/sessions"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const maxBreakdownRows = 8

// Events renders a human-readable, multi-axis filtered telemetry event feed (or JSON array).
func Events(dataDir string, filter app.EventFilter, asJSON bool, out io.Writer) int {
	entries, err := telemetry.ReadIncremental(dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(out, "events error: %v\n", err)
		return 1
	}
	entries = sessions.DefaultResolver().EnrichNormalized(entries)
	filtered := app.FilterEntries(entries, filter)
	if asJSON {
		if filtered == nil {
			filtered = []ports.TelemetryEntry{}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(filtered)
		return 0
	}

	_, _ = fmt.Fprintf(out, "orchestrAR Events (%d matching / %d total)\n", len(filtered), len(entries))
	if len(filtered) == 0 {
		_, _ = fmt.Fprintf(out, "  (no matching events)\n")
		return 0
	}
	for _, e := range filtered {
		ts := shortTS(e.TS)
		repo := shortRepo(e.Repo)
		folder := e.Folder
		if folder == "" {
			folder = "."
		}
		prov := providerTag(e.Provider)
		ses := sessions.DisplayName(e.ConversationID, e.SessionTitle)
		dec := strings.ToUpper(string(e.Decision))
		_, _ = fmt.Fprintf(out, "  %s [%s] [%s · %s · %s] %-9s (%.2fms) %s\n",
			ts, prov, repo, folder, ses, dec, e.LatencyMS, e.Summary)
	}
	return 0
}

// Efficacy renders the deterministic guardrail efficacy scorecard (or JSON report).
func Efficacy(cwd, dataDir string, filter app.EventFilter, asJSON bool, out io.Writer) int {
	entries, err := telemetry.ReadIncremental(dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(out, "efficacy error: %v\n", err)
		return 1
	}
	entries = sessions.DefaultResolver().EnrichNormalized(entries)
	filtered := app.FilterEntries(entries, filter)
	cfg, _, _ := config.Load(cwd)
	rep := app.ComputeEfficacy(filtered, EnabledHarnessNames(cfg))

	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return 0
	}

	_, _ = fmt.Fprintf(out, "orchestrAR Efficacy Scorecard\n")
	_, _ = fmt.Fprintf(out, "  scope:       events=%d | allow=%d deny=%d ask=%d warn=%d\n",
		rep.TotalEvents, rep.AllowCount, rep.DenyCount, rep.ForceAskCount, rep.WarnCount)
	_, _ = fmt.Fprintf(out, "  latency_ms:  p50=%.3f p95=%.3f max=%.3f\n", rep.P50MS, rep.P95MS, rep.MaxMS)
	_, _ = fmt.Fprintf(out, "  risk_tiers:  P0(security/anti-cheat)=%d | P1(arch/tdd/stop)=%d | P2(hygiene)=%d\n",
		rep.P0SecuritySaves, rep.P1CorrectnessSaves, rep.P2HygieneHits)
	_, _ = fmt.Fprintf(out, "  recovery:    %.1f%% (%d/%d deny episodes resolved cleanly)\n",
		rep.RecoveryRatePct, rep.RecoveredCount, rep.DenyEpisodes)
	_, _ = fmt.Fprintf(out, "  friction:    %.1f%% (%d repeated-deny loops)\n",
		rep.FrictionRatePct, rep.LoopCount)
	_, _ = fmt.Fprintf(out, "  overrides:   %.1f%% (%d bypass/unlock/mode events)\n",
		rep.OverrideRatePct, rep.OverrideCount)

	_, _ = fmt.Fprintf(out, "\nGuardrail Liveness:\n")
	for _, h := range rep.Liveness {
		_, _ = fmt.Fprintf(out, "  - %-20s %-8s eval=%-5d hits=%-4d (%.1f%%) p50=%dus\n",
			h.Name, h.Status, h.Evaluated, h.Hits, h.HitRatePct, h.P50US)
	}

	printBuckets(out, "By Provider", rep.ByProvider)
	printBuckets(out, "By Repo", rep.ByRepo)
	printBuckets(out, "By Folder", rep.ByFolder)
	printBuckets(out, "By Session", rep.BySession)
	return 0
}

func printBuckets(out io.Writer, title string, buckets []app.BucketStat) {
	if len(buckets) == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "\n%s:\n", title)
	limit := len(buckets)
	if limit > maxBreakdownRows {
		limit = maxBreakdownRows
	}
	for _, b := range buckets[:limit] {
		key := b.Key
		if title == "By Session" {
			if b.Label != "" {
				key = b.Label
			} else {
				key = shortSession(key)
			}
		}
		_, _ = fmt.Fprintf(out, "  - %-28s total=%-5d deny=%-3d ask=%-3d warn=%-3d\n",
			truncateRunes(key, 28), b.Total, b.Deny, b.ForceAsk, b.Warn)
	}
}

func shortTS(ts string) string {
	if len(ts) >= 19 {
		return ts[11:19]
	}
	return ts
}

func shortRepo(repo string) string {
	if strings.TrimSpace(repo) == "" {
		return "-"
	}
	return filepath.Base(filepath.ToSlash(repo))
}

func providerTag(p string) string {
	s := strings.ToLower(strings.TrimSpace(p))
	switch s {
	case "", "antigravity":
		return "AGY"
	case "claude":
		return "CLD"
	case "codex":
		return "CDX"
	case "agentplugins":
		return "AP"
	default:
		r := []rune(s)
		if len(r) > 3 {
			r = r[:3]
		}
		return strings.ToUpper(string(r))
	}
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

func shortSession(id string) string {
	s := strings.TrimSpace(id)
	if s == "" || s == "unknown" {
		return "ses:-"
	}
	if len(s) > 8 {
		return "ses:" + s[:8]
	}
	return "ses:" + s
}
