package report

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
)

const (
	ArtifactFileName  = "orchestrar-governance.md"
	artifactMaxEvents = 15
)

// ResolveArtifactPath resolves the target Markdown path for --artifact.
// If raw is an existing directory (or ends with a separator / has no .md extension),
// ArtifactFileName is appended inside it.
func ResolveArtifactPath(raw, transcriptPath string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "auto" {
		if transcriptPath != "" {
			return filepath.Join(filepath.Dir(transcriptPath), "artifacts", ArtifactFileName)
		}
		return ArtifactFileName
	}
	if strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, string(filepath.Separator)) || !strings.HasSuffix(strings.ToLower(trimmed), ".md") {
		return filepath.Join(trimmed, ArtifactFileName)
	}
	return trimmed
}

// RenderArtifactMarkdown renders a live Antigravity /artifact Markdown document
// combining Mermaid pipeline flow, efficacy scorecard, liveness matrix, and
// categorized human-readable events.
func RenderArtifactMarkdown(w io.Writer, cwd, dataDir, convID string, rep ReportData) error {
	entries, err := telemetry.ReadIncremental(dataDir)
	if err != nil {
		return err
	}
	filter := app.EventFilter{Session: convID}
	filtered := app.FilterEntries(entries, filter)
	repoRoot := config.ResolveRepoRoot(cwd)
	cfg, _, _ := config.Load(repoRoot)
	eff := app.ComputeEfficacy(filtered, inspect.EnabledHarnessNames(cfg))

	var b strings.Builder
	b.WriteString("# orchestrAR Governance & Efficacy Artifact\n\n")
	fmt.Fprintf(&b, "> [!NOTE]\n> Generated `%s` · Repo: `%s` · Session: `%s` · Total Events: `%d`\n\n",
		rep.GeneratedAt, shortArtifactRepo(repoRoot), nonEmptyLabel(convID, "all"), eff.TotalEvents)

	b.WriteString("## Live Governance Pipeline\n\n")
	b.WriteString("```mermaid\nflowchart LR\n")
	fmt.Fprintf(&b, "    AGY[\"Antigravity Hooks\"] --> DIS[\"Dispatcher (%d events)\"]\n", eff.TotalEvents)
	fmt.Fprintf(&b, "    DIS --> OK[\"Allow: %d\"]\n", eff.AllowCount)
	fmt.Fprintf(&b, "    DIS --> WARN[\"Warn: %d\"]\n", eff.WarnCount)
	fmt.Fprintf(&b, "    DIS --> ASK[\"Force Ask: %d\"]\n", eff.ForceAskCount)
	fmt.Fprintf(&b, "    DIS --> DENY[\"Deny: %d\"]\n", eff.DenyCount)
	b.WriteString("```\n\n")

	b.WriteString("## Efficacy Scorecard\n\n")
	b.WriteString("| Metric | Value |\n| :--- | ---: |\n")
	fmt.Fprintf(&b, "| Total Events | `%d` |\n", eff.TotalEvents)
	fmt.Fprintf(&b, "| Self-Correction Recovery Rate | `%.1f%%` (`%d/%d`) |\n", eff.RecoveryRatePct, eff.RecoveredCount, eff.DenyEpisodes)
	fmt.Fprintf(&b, "| Friction / Repeated-Deny Loops | `%.1f%%` (`%d`) |\n", eff.FrictionRatePct, eff.LoopCount)
	fmt.Fprintf(&b, "| Override Rate | `%.1f%%` (`%d`) |\n", eff.OverrideRatePct, eff.OverrideCount)
	fmt.Fprintf(&b, "| Risk Tiers (`P0 / P1 / P2`) | `%d / %d / %d` |\n", eff.P0SecuritySaves, eff.P1CorrectnessSaves, eff.P2HygieneHits)
	fmt.Fprintf(&b, "| Latency (`p50 / p95 / max`) | `%.3f / %.3f / %.3f ms` |\n", eff.P50MS, eff.P95MS, eff.MaxMS)
	if rep.Transcript.TotalTokens > 0 {
		fmt.Fprintf(&b, "| Token Spend (Cache Hit) | `%d` (`%.1f%%`) |\n", rep.Transcript.TotalTokens, rep.Transcript.CacheHitPct)
	}
	b.WriteString("\n")

	if len(eff.Liveness) > 0 {
		b.WriteString("## Guardrail Liveness\n\n")
		b.WriteString("| Guardrail | Status | Evaluated | Hits | p50 (µs) |\n| :--- | :--- | ---: | ---: | ---: |\n")
		for _, h := range eff.Liveness {
			fmt.Fprintf(&b, "| `%s` | `%s` | %d | %d | %d |\n", h.Name, h.Status, h.Evaluated, h.Hits, h.P50US)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Recent Human-Readable Events\n\n")
	if len(filtered) == 0 {
		b.WriteString("_No matching governance events recorded yet._\n")
		_, err = io.WriteString(w, b.String())
		return err
	}
	b.WriteString("| Repo | Folder | Session | Decision | Action & Outcome |\n| :--- | :--- | :--- | :--- | :--- |\n")
	start := len(filtered) - artifactMaxEvents
	if start < 0 {
		start = 0
	}
	for _, e := range filtered[start:] {
		ses := e.ConversationID
		if len(ses) > 8 {
			ses = ses[:8]
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | `%s` | %s |\n",
			shortArtifactRepo(e.Repo),
			nonEmptyLabel(e.Folder, "."),
			nonEmptyLabel(ses, "-"),
			strings.ToUpper(string(e.Decision)),
			strings.ReplaceAll(e.Summary, "|", "\\|"),
		)
	}
	_, err = io.WriteString(w, b.String())
	return err
}

func shortArtifactRepo(repo string) string {
	if strings.TrimSpace(repo) == "" {
		return "-"
	}
	return filepath.Base(filepath.ToSlash(repo))
}

func nonEmptyLabel(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}
