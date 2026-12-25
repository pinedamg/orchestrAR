package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/agentplugins"
	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/stopgate"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	formatAntigravity  = "antigravity"
	formatAgentPlugins = "agentplugins"
)

func cmdHook(args []string, dataDir string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	mode := hookMode(args)
	format := hookFormat(args)
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] recovered panic: %v\n", r)
			if mode == "post-test" || mode == "stop" {
				_, _ = io.WriteString(stdout, "{}\n")
			} else {
				d := domain.DenyWithRemediation(
					"orchestrar_hook",
					fmt.Sprintf("internal hook panic: %v", r),
					"check orchestrar health and inspect the command/payload before retrying",
				)
				writeJSON(stdout, antigravity.HookResponse{Decision: string(d.Kind), Reason: d.Reason})
			}
			code = 0
		}
	}()

	switch mode {
	case "session-start":
		return runSessionStartHook(args, dataDir, stdin, stderr, stdout)
	case "pre":
		return runPreHook(dataDir, format, stdin, stdout, stderr)
	case "post-test":
		return runPostTestHook(dataDir, stdin, stderr, stdout)
	case "stop":
		return runStopHook(dataDir, format, stdin, stdout, stderr)
	default:
		writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
		return 0
	}
}

func hookFormat(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "--format" && i+1 < len(args) {
			return strings.ToLower(strings.TrimSpace(args[i+1]))
		}
		if strings.HasPrefix(args[i], "--format=") {
			return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(args[i], "--format=")))
		}
	}
	return formatAntigravity
}

func hookMode(args []string) string {
	for _, a := range args {
		if a == "--session-start" {
			return "session-start"
		}
		if a == "--pre" {
			return "pre"
		}
		if a == "--post-test" || a == "--post" {
			return "post-test"
		}
		if a == "--stop" {
			return "stop"
		}
	}
	return ""
}

func runPreHook(dataDir, format string, stdin io.Reader, stdout, stderr io.Writer) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
		return 0
	}

	var ev domain.Event
	var ok bool
	if format == formatAgentPlugins {
		ev, ok, err = agentplugins.ParsePreToolUse(raw)
	} else {
		ev, ok, err = antigravity.ParsePreToolUse(raw)
	}
	if err != nil || !ok {
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] payload notice: %v\n", err)
		}
		writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
		return 0
	}

	cfg, err := loadHookConfig(ev.CWD, stderr)
	if err != nil {
		d := domain.DenyWithRemediation(
			"config",
			err.Error(),
			"fix orchestrar.toml (or validate against schemas/orchestrar.schema.json) before retrying",
		)
		writeJSON(stdout, antigravity.HookResponse{Decision: string(d.Kind), Reason: d.Reason})
		return 0
	}
	dispatcher, _ := buildDispatcher(cfg, dataDir)
	decision := dispatcher.Evaluate(context.Background(), ev)
	if format == formatAgentPlugins {
		writeJSON(stdout, agentplugins.RenderPreResponse(decision, stderr))
		return 0
	}
	writeJSON(stdout, antigravity.RenderHookResponse(decision, stderr))
	return 0
}

func runPostTestHook(dataDir string, stdin io.Reader, stderr, stdout io.Writer) int {
	defer func() {
		_, _ = io.WriteString(stdout, "{}\n")
	}()

	raw, err := io.ReadAll(stdin)
	if err != nil {
		return 0
	}
	ev, ok, err := antigravity.ParsePostToolUse(raw)
	if err != nil || !ok {
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] post-tool notice: %v\n", err)
		}
		return 0
	}

	cfg, err := loadHookConfig(ev.CWD, stderr)
	if err != nil {
		return 0
	}
	dispatcher, _ := buildDispatcher(cfg, dataDir)
	_ = dispatcher.Evaluate(context.Background(), ev)
	return 0
}

func runStopHook(dataDir, format string, stdin io.Reader, stdout, stderr io.Writer) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		writeJSON(stdout, antigravity.StopResponse{})
		return 0
	}
	var payload antigravity.StopPayload
	if format == formatAgentPlugins {
		ap, parseErr := agentplugins.ParseStop(raw)
		if parseErr != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] stop payload notice: %v\n", parseErr)
			writeJSON(stdout, agentplugins.StopResponse{})
			return 0
		}
		payload = antigravity.StopPayload{
			ConversationID:     ap.ConversationID,
			CWD:                ap.CWD,
			TerminationReason:  ap.TerminationReason,
			ContinuationActive: ap.ContinuationActive,
		}
	} else {
		payload, err = antigravity.ParseStop(raw)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] stop payload notice: %v\n", err)
			writeJSON(stdout, antigravity.StopResponse{})
			return 0
		}
	}
	cfg, err := loadHookConfig(payload.CWD, stderr)
	if err != nil || !cfg.Stop.Enabled {
		writeJSON(stdout, antigravity.StopResponse{})
		return 0
	}
	repoRoot := config.ResolveRepoRoot(payload.CWD)
	changed, diffText := stopgate.CollectGitChanges(repoRoot)
	store := state.NewFileStore(dataDir)
	verifier := func(ctx context.Context, level stopgate.CheckLevel, files []string) error {
		return stopgate.DefaultVerify(ctx, repoRoot, level, files, func(targets []string) error {
			var cOut, cErr bytes.Buffer
			if code := cmdCheck(targets, dataDir, &cOut, &cErr); code != 0 {
				return fmt.Errorf("orchestrar check failed:\n%s", cErr.String())
			}
			return nil
		})
	}
	start := time.Now()
	level := stopgate.ClassifyChanges(cfg.Stop, changed, diffText)
	resp := stopgate.EvaluateStop(context.Background(), cfg.Stop, store, repoRoot, payload, changed, diffText, verifier)
	recordStopTelemetry(cfg, dataDir, repoRoot, payload, level, changed, resp, time.Since(start))
	if format == formatAgentPlugins {
		writeJSON(stdout, agentplugins.RenderStopResponse(resp.Decision, resp.Reason))
		return 0
	}
	writeJSON(stdout, resp)
	return 0
}

func loadHookConfig(cwd string, stderr io.Writer) (domain.Config, error) {
	cfgDir := cwd
	if cfgDir == "" {
		cfgDir, _ = os.Getwd()
	}
	cfg, _, warnings, err := config.LoadWithWarnings(cfgDir)
	for _, w := range warnings {
		_, _ = fmt.Fprintf(stderr, "[orchestrAR config warning] %s\n", w)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[orchestrAR] config error: %v\n", err)
		return cfg, err
	}
	return cfg, nil
}
