package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/app"
)

func cmdEvents(args []string, dataDir string, stdout, stderr io.Writer) int {
	filter, asJSON, err := parseFilterArgs(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "events: %v\n", err)
		return 1
	}
	return inspect.Events(dataDir, filter, asJSON, stdout)
}

func cmdEfficacy(args []string, dataDir string, stdout, stderr io.Writer) int {
	filter, asJSON, err := parseFilterArgs(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "efficacy: %v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	return inspect.Efficacy(cwd, dataDir, filter, asJSON, stdout)
}

func cmdTelemetry(args []string, dataDir string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "compact" {
		_, _ = fmt.Fprintln(stderr, "Usage: orchestrar telemetry compact")
		return 1
	}
	archive, err := telemetry.CompactRotated(dataDir)
	if err != nil {
		if os.IsNotExist(err) {
			_, _ = fmt.Fprintln(stdout, "no rotated events file to compact")
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "telemetry compact: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "compacted %s\n", archive)
	return 0
}

func parseFilterArgs(args []string) (app.EventFilter, bool, error) {
	var f app.EventFilter
	asJSON := false
	nextVal := func(flag string, i *int) (string, error) {
		if *i+1 >= len(args) {
			return "", fmt.Errorf("flag %s requires a value", flag)
		}
		*i++
		return args[*i], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		var err error
		switch {
		case a == "--json":
			asJSON = true
		case a == "--repo":
			if f.Repo, err = nextVal("--repo", &i); err != nil {
				return f, false, err
			}
		case strings.HasPrefix(a, "--repo="):
			f.Repo = strings.TrimPrefix(a, "--repo=")
		case a == "--folder":
			if f.Folder, err = nextVal("--folder", &i); err != nil {
				return f, false, err
			}
		case strings.HasPrefix(a, "--folder="):
			f.Folder = strings.TrimPrefix(a, "--folder=")
		case a == "--session":
			if f.Session, err = nextVal("--session", &i); err != nil {
				return f, false, err
			}
		case strings.HasPrefix(a, "--session="):
			f.Session = strings.TrimPrefix(a, "--session=")
		case a == "--provider":
			if f.Provider, err = nextVal("--provider", &i); err != nil {
				return f, false, err
			}
		case strings.HasPrefix(a, "--provider="):
			f.Provider = strings.TrimPrefix(a, "--provider=")
		case a == "--decision":
			if f.Decision, err = nextVal("--decision", &i); err != nil {
				return f, false, err
			}
		case strings.HasPrefix(a, "--decision="):
			f.Decision = strings.TrimPrefix(a, "--decision=")
		case a == "--rule":
			if f.Rule, err = nextVal("--rule", &i); err != nil {
				return f, false, err
			}
		case strings.HasPrefix(a, "--rule="):
			f.Rule = strings.TrimPrefix(a, "--rule=")
		case a == "--limit":
			raw, err := nextVal("--limit", &i)
			if err != nil {
				return f, false, err
			}
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				return f, false, fmt.Errorf("invalid --limit %q", raw)
			}
			f.Limit = n
		case strings.HasPrefix(a, "--limit="):
			raw := strings.TrimPrefix(a, "--limit=")
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				return f, false, fmt.Errorf("invalid --limit %q", raw)
			}
			f.Limit = n
		default:
			return f, false, fmt.Errorf("unknown flag %q", a)
		}
	}
	return f, asJSON, nil
}
