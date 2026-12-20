package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/harnesses"
	"github.com/pinedamg/orchestrAR/internal/adapters/languages/golang"
	"github.com/pinedamg/orchestrAR/internal/adapters/rules"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: orchestrar <hook --pre | check [paths...] | sync | init [--force] | version>")
		return 1
	}

	switch args[0] {
	case "hook":
		return cmdHook(args[1:], stdin, stdout, stderr)
	case "check":
		return cmdCheck(args[1:], stdout, stderr)
	case "sync":
		return cmdSync(stdout, stderr)
	case "init":
		return cmdInit(args[1:], stdout, stderr)
	case "version":
		_, _ = fmt.Fprintf(stdout, "orchestrar %s\n", Version)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 1
	}
}

func buildDispatcher(cfg domain.Config) (*app.Dispatcher, []ports.LanguageAdapter) {
	var h []ports.Harness
	h = append(h, harnesses.NewLineBudgetHarness(cfg.Limits))
	h = append(h, harnesses.NewShellSafetyHarness(cfg.Safety))
	for _, ext := range cfg.Harnesses.External {
		if ext.Enabled {
			h = append(h, harnesses.NewCommandHarness(ext))
		}
	}

	var langs []ports.LanguageAdapter
	if cfg.Languages.Go.Enabled {
		langs = append(langs, golang.NewAdapter(cfg.Languages.Go))
	}

	var sink ports.EventSink
	if cfg.Telemetry.Enabled {
		sink = telemetry.NewJSONLSink("", cfg.Telemetry.MaxFileMB)
	}
	return app.NewDispatcher(h, langs, sink), langs
}

func cmdHook(args []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(stderr, "[orchestrAR] recovered panic: %v\n", r)
			writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
			code = 0
		}
	}()

	isPre := false
	for _, a := range args {
		if a == "--pre" {
			isPre = true
		}
	}
	if !isPre {
		writeJSON(stdout, antigravity.HookResponse{Decision: string(domain.DecisionAllow)})
		return 0
	}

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

	cfgDir := ev.CWD
	if cfgDir == "" {
		cfgDir, _ = os.Getwd()
	}
	cfg, _, err := config.Load(cfgDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[orchestrAR] config notice: %v\n", err)
	}

	dispatcher, _ := buildDispatcher(cfg)
	decision := dispatcher.Evaluate(context.Background(), ev)
	resp := antigravity.RenderHookResponse(decision, stderr)
	writeJSON(stdout, resp)
	return 0
}

func cmdCheck(args []string, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	cfg, _, err := config.Load(cwd)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config: %v\n", err)
		return 1
	}
	dispatcher, langs := buildDispatcher(cfg)
	files, err := collectCheckFiles(cwd, args, cfg.Limits.IgnorePaths)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "collect files: %v\n", err)
		return 1
	}

	failed := 0
	ctx := context.Background()
	for _, f := range files {
		data, readErr := os.ReadFile(f)
		if readErr != nil {
			continue
		}
		content := string(data)
		lines := antigravity.CountLines(content)
		rel, relErr := filepath.Rel(cwd, f)
		if relErr != nil {
			rel = f
		}
		ev := domain.Event{
			ProtocolVersion: domain.ProtocolVersion,
			Kind:            domain.EventCheck,
			Mode:            domain.ModeCheck,
			CWD:             cwd,
			VirtualFile: &domain.VirtualFile{
				Path:             rel,
				Exists:           true,
				ExistingLines:    lines,
				ProspectiveLines: lines,
				Content:          content,
			},
		}
		d := dispatcher.Evaluate(ctx, ev)
		if d.Kind == domain.DecisionDeny {
			failed++
			_, _ = fmt.Fprintf(stderr, "DENY [%s] %s: %s\n", d.Rule, rel, d.Reason)
		} else if d.Kind == domain.DecisionWarn {
			_, _ = fmt.Fprintf(stderr, "WARN [%s] %s: %s\n", d.Rule, rel, d.Reason)
		}
	}

	for _, lang := range langs {
		if lang.Detect(cwd) {
			d := lang.ArchCheck(ctx, cwd)
			if d.Kind == domain.DecisionDeny {
				failed++
				_, _ = fmt.Fprintf(stderr, "DENY [%s]: %s\n", d.Rule, d.Reason)
			}
		}
	}

	if failed > 0 {
		_, _ = fmt.Fprintf(stdout, "orchestrar check: FAILED (%d violation(s) across %d file(s))\n", failed, len(files))
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "orchestrar check: OK (%d file(s) checked)\n", len(files))
	return 0
}

func cmdSync(stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	cfg, _, err := config.Load(cwd)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config: %v\n", err)
		return 1
	}
	written, err := rules.NewCompiler().Sync(cwd, cfg.Rules.Enabled)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "sync: %v\n", err)
		return 1
	}
	for _, p := range written {
		_, _ = fmt.Fprintf(stdout, "synced %s\n", p)
	}
	return 0
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	force := false
	for _, a := range args {
		if a == "--force" {
			force = true
		}
	}
	target := config.ConfigFileName
	if _, err := os.Stat(target); err == nil && !force {
		_, _ = fmt.Fprintf(stderr, "%s already exists (use --force to overwrite)\n", target)
		return 1
	}
	if err := os.WriteFile(target, []byte(config.StarterTOML()), 0o644); err != nil {
		_, _ = fmt.Fprintf(stderr, "write %s: %v\n", target, err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "created %s\n", target)
	return 0
}

func collectCheckFiles(root string, args, ignorePatterns []string) ([]string, error) {
	var files []string
	walk := func(target string) error {
		return filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			if d.IsDir() {
				if p != root && (strings.HasPrefix(d.Name(), ".") || harnesses.IsIgnored(rel, ignorePatterns)) {
					return filepath.SkipDir
				}
				return nil
			}
			if !harnesses.IsIgnored(rel, ignorePatterns) {
				files = append(files, p)
			}
			return nil
		})
	}
	if len(args) == 0 || (len(args) == 1 && args[0] == "./...") {
		return files, walk(root)
	}
	for _, a := range args {
		if a == "./..." {
			continue
		}
		abs := a
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, a)
		}
		info, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if info.IsDir() {
			if err := walk(abs); err != nil {
				return files, err
			}
			continue
		}
		rel, _ := filepath.Rel(root, abs)
		if !harnesses.IsIgnored(rel, ignorePatterns) {
			files = append(files, abs)
		}
	}
	return files, nil
}

func writeJSON(w io.Writer, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		_, _ = io.WriteString(w, "{\"decision\":\"allow\"}\n")
		return
	}
	_, _ = w.Write(append(data, '\n'))
}
