package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/adapters/tui"
	"github.com/pinedamg/orchestrAR/internal/core/app"
)

func cmdWatch(args []string, dataDir string, stdout, stderr io.Writer) int {
	var filter app.EventFilter
	once := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--once":
			once = true
		case a == "--repo" && i+1 < len(args):
			filter.Repo = args[i+1]
			i++
		case strings.HasPrefix(a, "--repo="):
			filter.Repo = strings.TrimPrefix(a, "--repo=")
		case a == "--folder" && i+1 < len(args):
			filter.Folder = args[i+1]
			i++
		case strings.HasPrefix(a, "--folder="):
			filter.Folder = strings.TrimPrefix(a, "--folder=")
		case a == "--session" && i+1 < len(args):
			filter.Session = args[i+1]
			i++
		case strings.HasPrefix(a, "--session="):
			filter.Session = strings.TrimPrefix(a, "--session=")
		case a == "--decision" && i+1 < len(args):
			filter.Decision = args[i+1]
			i++
		case strings.HasPrefix(a, "--decision="):
			filter.Decision = strings.TrimPrefix(a, "--decision=")
		case a == "--rule" && i+1 < len(args):
			filter.Rule = args[i+1]
			i++
		case strings.HasPrefix(a, "--rule="):
			filter.Rule = strings.TrimPrefix(a, "--rule=")
		default:
			_, _ = fmt.Fprintf(stderr, "unknown watch flag %q\n", a)
			return 1
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}

	opts := tui.Options{
		CWD:      cwd,
		DataDir:  dataDir,
		Filter:   filter,
		OnceOnly: once,
	}
	if once {
		out, err := tui.RenderOnce(opts)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "watch: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintln(stdout, out)
		return 0
	}
	if err := tui.Run(opts); err != nil {
		_, _ = fmt.Fprintf(stderr, "watch: %v\n", err)
		return 1
	}
	return 0
}
