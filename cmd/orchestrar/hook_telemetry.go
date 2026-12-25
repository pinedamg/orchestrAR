package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/stopgate"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

type sessionStartResponse struct {
	InjectSteps []injectedStep `json:"injectSteps,omitempty"`
}

type injectedStep struct {
	SystemMessage injectedSystemMessage `json:"systemMessage"`
}

type injectedSystemMessage struct {
	SystemMessage string            `json:"systemMessage"`
	Metadata      map[string]string `json:"metadata,omitempty"`
}

func runSessionStartHook(args []string, dataDir string, stdin io.Reader, stderr, stdout io.Writer) int {
	forceBanner := hasFlag(args, "--banner")
	emitted := false
	defer func() {
		if !emitted {
			_, _ = io.WriteString(stdout, "{}\n")
		}
	}()
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return 0
	}
	ev, err := antigravity.ParseSessionStart(raw)
	if err != nil {
		return 0
	}
	cfg, err := loadHookConfig(ev.CWD, stderr)
	if err != nil {
		return 0
	}
	if cfg.Telemetry.Enabled {
		recordTelemetry(cfg, dataDir, ports.TelemetryEntry{
			SchemaVersion:  ports.TelemetrySchemaVersion,
			TS:             time.Now().UTC().Format(time.RFC3339Nano),
			HookKind:       string(domain.EventSessionStart),
			Repo:           ev.RepoRoot,
			Folder:         ".",
			ConversationID: ev.ConversationID,
			Model:          ev.ModelName,
			Rule:           "session_start",
			Decision:       domain.DecisionAllow,
			Evaluated:      []ports.HarnessEval{{Name: "session_start", Decision: domain.DecisionAllow}},
		})
	}
	if cfg.UI.SessionBanner || forceBanner {
		md := formatSessionBanner(cfg, dataDir, ev.RepoRoot)
		writeJSON(stdout, sessionStartResponse{
			InjectSteps: []injectedStep{
				{
					SystemMessage: injectedSystemMessage{
						SystemMessage: "",
						Metadata:      map[string]string{"user_markdown": md},
					},
				},
			},
		})
		emitted = true
	}
	return 0
}

func formatSessionBanner(cfg domain.Config, dataDir, repoRoot string) string {
	repoName := filepath.Base(filepath.ToSlash(repoRoot))
	if repoName == "" || repoName == "." {
		repoName = "workspace"
	}
	preset := strings.TrimSpace(cfg.Architecture.Preset)
	if preset == "" {
		preset = "off"
	}
	harnesses := inspect.EnabledHarnessNames(cfg)
	parts := []string{
		fmt.Sprintf("🛡️ **orchestrAR v2** · Repo: `%s`", repoName),
		fmt.Sprintf("Preset: `%s`", preset),
		fmt.Sprintf("Active guardrails: `%s`", strings.Join(harnesses, ", ")),
	}
	store := state.NewFileStore(dataDir)
	if st, err := store.Load(repoRoot, ports.RepoPolicyConvID); err == nil && st.Policy != nil {
		if st.Policy.Mode == "fix" {
			parts = append(parts, "Mode: `fix` (tests read-only)")
		}
		if rem := st.Policy.UnlockUntilUnix - time.Now().Unix(); rem > 0 {
			parts = append(parts, fmt.Sprintf("Lease: `unlocked` (%ds left)", rem))
		}
	}
	return strings.Join(parts, " · ")
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func recordStopTelemetry(cfg domain.Config, dataDir, repoRoot string, payload antigravity.StopPayload, level stopgate.CheckLevel, changed []string, resp antigravity.StopResponse, elapsed time.Duration) {
	if !cfg.Telemetry.Enabled {
		return
	}
	dec := domain.DecisionAllow
	if resp.Decision == "continue" {
		dec = domain.DecisionDeny
	}
	latMS := float64(elapsed.Microseconds()) / 1000.0
	recordTelemetry(cfg, dataDir, ports.TelemetryEntry{
		SchemaVersion:  ports.TelemetrySchemaVersion,
		TS:             time.Now().UTC().Format(time.RFC3339Nano),
		HookKind:       string(domain.EventStop),
		Repo:           repoRoot,
		Folder:         ".",
		ConversationID: payload.ConversationID,
		Model:          payload.ModelName,
		Target:         payload.TerminationReason,
		LinesDelta:     len(changed),
		Rule:           stopgate.RuleStopGate,
		Decision:       dec,
		Reason:         resp.Reason,
		LatencyMS:      latMS,
		StopLevel:      string(level),
		Evaluated:      []ports.HarnessEval{{Name: stopgate.RuleStopGate, Decision: dec, LatencyUS: elapsed.Microseconds()}},
	})
}

func recordCLIAuditTelemetry(cfg domain.Config, dataDir, repoRoot, bypassKind, rule, reason string) {
	if !cfg.Telemetry.Enabled {
		return
	}
	recordTelemetry(cfg, dataDir, ports.TelemetryEntry{
		SchemaVersion:  ports.TelemetrySchemaVersion,
		TS:             time.Now().UTC().Format(time.RFC3339Nano),
		HookKind:       string(domain.EventCLIAudit),
		Repo:           repoRoot,
		Folder:         ".",
		ConversationID: "_cli",
		Rule:           rule,
		Decision:       domain.DecisionAllow,
		Reason:         reason,
		BypassKind:     bypassKind,
	})
}

func recordCheckSummaryTelemetry(cfg domain.Config, dataDir, cwd string, fileCount, failed int, elapsed time.Duration) {
	if !cfg.Telemetry.Enabled {
		return
	}
	dec := domain.DecisionAllow
	reason := ""
	if failed > 0 {
		dec = domain.DecisionDeny
		reason = "check backstop violations detected"
	}
	repoRoot := config.ResolveRepoRoot(cwd)
	recordTelemetry(cfg, dataDir, ports.TelemetryEntry{
		SchemaVersion:  ports.TelemetrySchemaVersion,
		TS:             time.Now().UTC().Format(time.RFC3339Nano),
		HookKind:       string(domain.EventCheck),
		Repo:           repoRoot,
		Folder:         ".",
		ConversationID: "_check",
		LinesDelta:     fileCount,
		Rule:           "orchestrar_check",
		Decision:       dec,
		Reason:         reason,
		LatencyMS:      float64(elapsed.Microseconds()) / 1000.0,
	})
}

func recordTelemetry(cfg domain.Config, dataDir string, entry ports.TelemetryEntry) {
	entry.Summary = app.BuildSummary(entry)
	sink := telemetry.NewJSONLSink(telemetry.EventsPath(dataDir), cfg.Telemetry.MaxFileMB)
	_ = sink.Record(entry)
}
