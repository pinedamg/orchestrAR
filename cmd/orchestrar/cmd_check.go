package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
	"github.com/pinedamg/orchestrAR/internal/adapters/harnesses"
	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func cmdCheck(args []string, dataDir string, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	return runCheckInDir(cwd, args, dataDir, stdout, stderr)
}

func runCheckInDir(dir string, args []string, dataDir string, stdout, stderr io.Writer) int {
	cfg, _, err := config.Load(dir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config: %v\n", err)
		return 1
	}
	dispatcher, langs := buildDispatcher(cfg, dataDir)
	files, err := collectCheckFiles(dir, args, cfg.Limits.IgnorePaths)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "collect files: %v\n", err)
		return 1
	}

	failed := 0
	start := time.Now()
	ctx := context.Background()
	for _, f := range files {
		data, readErr := os.ReadFile(f)
		if readErr != nil {
			continue
		}
		content := string(data)
		lines := hookio.CountLines(content)
		rel, relErr := filepath.Rel(dir, f)
		if relErr != nil {
			rel = f
		}
		ev := domain.Event{
			ProtocolVersion: domain.ProtocolVersion,
			Kind:            domain.EventCheck,
			Mode:            domain.ModeCheck,
			CWD:             dir,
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
		if lang.Detect(dir) {
			d := lang.ArchCheck(ctx, dir)
			if d.Kind == domain.DecisionDeny {
				failed++
				_, _ = fmt.Fprintf(stderr, "DENY [%s]: %s\n", d.Rule, d.Reason)
			}
		}
	}

	recordCheckSummaryTelemetry(cfg, dataDir, dir, len(files), failed, time.Since(start))
	if failed > 0 {
		_, _ = fmt.Fprintf(stdout, "orchestrar check: FAILED (%d violation(s) across %d file(s))\n", failed, len(files))
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "orchestrar check: OK (%d file(s) checked)\n", len(files))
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
