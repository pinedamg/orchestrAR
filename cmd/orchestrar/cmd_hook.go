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
	"github.com/pinedamg/orchestrAR/internal/adapters/claudecode"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/stopgate"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	formatAntigravity  = "antigravity"
	formatClaude       = "claude"
	formatCodex        = "codex"
	formatAgentPlugins = "agentplugins"
)

func resolveHostAdapter(format string, stderr io.Writer) hookio.HostAdapter {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", formatAntigravity:
		return antigravity.NewAdapter()
	case formatClaude, "claudecode":
		return claudecode.NewAdapter()
	case formatCodex:
		return agentplugins.NewAdapter(agentplugins.WithProvider(formatCodex))
	case formatAgentPlugins:
		return agentplugins.NewAdapter()
	default:
		if stderr != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] unknown hook --format %q, falling back to %q\n", format, formatAntigravity)
		}
		return antigravity.NewAdapter()
	}
}

func cmdHook(args []string, dataDir string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	mode := hookMode(args)
	adapter := resolveHostAdapter(hookFormat(args), stderr)
	emitted := false
	emit := func(out hookio.HookOutput) int {
		if emitted {
			return out.ExitCode
		}
		emitted = true
		return hookio.WriteOutput(out, stdout, stderr)
	}
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] recovered panic: %v\n", r)
			if emitted {
				return
			}
			switch mode {
			case "stop":
				code = emit(adapter.RenderStopResult(hookio.StopResult{}))
			case "session-start":
				code = emit(adapter.RenderSessionBanner(""))
			case "post-test":
				code = emit(adapter.RenderPostOutput())
			default:
				code = emit(adapter.RenderPrePanic(r))
			}
		}
	}()

	switch mode {
	case "session-start":
		return runSessionStartHook(args, dataDir, adapter, stdin, stdout, stderr, emit)
	case "pre":
		return runPreHook(dataDir, adapter, stdin, stdout, stderr, emit)
	case "post-test":
		return runPostTestHook(dataDir, adapter, stdin, stdout, stderr, emit)
	case "stop":
		return runStopHook(dataDir, adapter, stdin, stdout, stderr, emit)
	default:
		return emit(adapter.RenderPreDecision(domain.AllowDecision("hook")))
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

func runPreHook(dataDir string, adapter hookio.HostAdapter, stdin io.Reader, stdout, stderr io.Writer, emit func(hookio.HookOutput) int) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return emit(adapter.RenderPreDecision(domain.AllowDecision("hook")))
	}

	ev, ok, err := adapter.ParsePreToolUse(raw)
	if err != nil || !ok {
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] payload notice: %v\n", err)
		}
		return emit(adapter.RenderPreDecision(domain.AllowDecision("hook")))
	}

	cfg, err := loadHookConfig(ev.CWD, stderr)
	if err != nil {
		d := domain.DenyWithRemediation(
			"config",
			err.Error(),
			"fix orchestrar.toml (or validate against schemas/orchestrar.schema.json) before retrying",
		)
		return emit(adapter.RenderPreDecision(d))
	}
	dispatcher, _ := buildDispatcher(cfg, dataDir)
	decision := dispatcher.Evaluate(context.Background(), ev)
	return emit(adapter.RenderPreDecision(decision))
}

func runPostTestHook(dataDir string, adapter hookio.HostAdapter, stdin io.Reader, stdout, stderr io.Writer, emit func(hookio.HookOutput) int) int {
	defer func() {
		_ = emit(adapter.RenderPostOutput())
	}()

	raw, err := io.ReadAll(stdin)
	if err != nil {
		return 0
	}
	ev, ok, err := adapter.ParsePostToolUse(raw)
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

func runStopHook(dataDir string, adapter hookio.HostAdapter, stdin io.Reader, stdout, stderr io.Writer, emit func(hookio.HookOutput) int) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return emit(adapter.RenderStopResult(hookio.StopResult{}))
	}
	req, err := adapter.ParseStop(raw)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[orchestrAR] stop payload notice: %v\n", err)
		return emit(adapter.RenderStopResult(hookio.StopResult{}))
	}
	if req.ShortCircuit {
		return emit(adapter.RenderStopResult(hookio.StopResult{}))
	}
	cfg, err := loadHookConfig(req.CWD, stderr)
	if err != nil || !cfg.Stop.Enabled {
		return emit(adapter.RenderStopResult(hookio.StopResult{}))
	}
	repoRoot := config.ResolveRepoRoot(req.CWD)
	changed, diffText := stopgate.CollectGitChanges(repoRoot)
	store := state.NewFileStore(dataDir)
	verifier := func(ctx context.Context, level stopgate.CheckLevel, files []string) error {
		return stopgate.DefaultVerify(ctx, repoRoot, level, files, func(targets []string) error {
			var cOut, cErr bytes.Buffer
			if code := runCheckInDir(repoRoot, targets, dataDir, &cOut, &cErr); code != 0 {
				return fmt.Errorf("orchestrar check failed:\n%s", cErr.String())
			}
			return nil
		})
	}
	start := time.Now()
	result, level, attempt := stopgate.EvaluateStopRequest(context.Background(), cfg.Stop, store, repoRoot, req, changed, diffText, verifier)
	recordStopTelemetry(cfg, dataDir, repoRoot, req, level, attempt, changed, result, time.Since(start))
	return emit(adapter.RenderStopResult(result))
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
