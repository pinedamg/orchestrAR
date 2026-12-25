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
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--json":
			asJSON = true
		case a == "--repo" && i+1 < len(args):
			f.Repo = args[i+1]
			i++
		case strings.HasPrefix(a, "--repo="):
			f.Repo = strings.TrimPrefix(a, "--repo=")
		case a == "--folder" && i+1 < len(args):
			f.Folder = args[i+1]
			i++
		case strings.HasPrefix(a, "--folder="):
			f.Folder = strings.TrimPrefix(a, "--folder=")
		case a == "--session" && i+1 < len(args):
			f.Session = args[i+1]
			i++
		case strings.HasPrefix(a, "--session="):
			f.Session = strings.TrimPrefix(a, "--session=")
		case a == "--decision" && i+1 < len(args):
			f.Decision = args[i+1]
			i++
		case strings.HasPrefix(a, "--decision="):
			f.Decision = strings.TrimPrefix(a, "--decision=")
		case a == "--rule" && i+1 < len(args):
			f.Rule = args[i+1]
			i++
		case strings.HasPrefix(a, "--rule="):
			f.Rule = strings.TrimPrefix(a, "--rule=")
		case a == "--limit" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				return f, false, fmt.Errorf("invalid --limit %q", args[i+1])
			}
			f.Limit = n
			i++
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
