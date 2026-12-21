package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func cmdHook(args []string, dataDir string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	mode := hookMode(args)
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] recovered panic: %v\n", r)
			if mode == "post-test" {
				_, _ = io.WriteString(stdout, "{}\n")
			} else {
				writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
			}
			code = 0
		}
	}()

	switch mode {
	case "pre":
		return runPreHook(dataDir, stdin, stdout, stderr)
	case "post-test":
		return runPostTestHook(dataDir, stdin, stderr, stdout)
	default:
		writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
		return 0
	}
}

func hookMode(args []string) string {
	for _, a := range args {
		if a == "--pre" {
			return "pre"
		}
		if a == "--post-test" {
			return "post-test"
		}
	}
	return ""
}

func runPreHook(dataDir string, stdin io.Reader, stdout, stderr io.Writer) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
		return 0
	}

	ev, ok, err := antigravity.ParsePreToolUse(raw)
	if err != nil || !ok {
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] payload notice: %v\n", err)
		}
		writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
		return 0
	}

	cfg := loadHookConfig(ev.CWD, stderr)
	dispatcher, _ := buildDispatcher(cfg, dataDir)
	decision := dispatcher.Evaluate(context.Background(), ev)
	resp := antigravity.RenderHookResponse(decision, stderr)
	writeJSON(stdout, resp)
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

	cfg := loadHookConfig(ev.CWD, stderr)
	dispatcher, _ := buildDispatcher(cfg, dataDir)
	_ = dispatcher.Evaluate(context.Background(), ev)
	return 0
}

func loadHookConfig(cwd string, stderr io.Writer) domain.Config {
	cfgDir := cwd
	if cfgDir == "" {
		cfgDir, _ = os.Getwd()
	}
	cfg, _, err := config.Load(cfgDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[orchestrAR] config notice: %v\n", err)
	}
	return cfg
}
