package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pinedamg/orchestrAR/internal/adapters/tui"
)

func cmdWatch(args []string, dataDir string, stdout, stderr io.Writer) int {
	once := false
	filterArgs := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--once" {
			once = true
			continue
		}
		filterArgs = append(filterArgs, a)
	}
	filter, _, err := parseFilterArgs(filterArgs)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "watch: %v\n", err)
		return 1
	}

	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}

	opts := tui.Options{
		CWD:     cwd,
		DataDir: dataDir,
		Filter:  filter,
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
