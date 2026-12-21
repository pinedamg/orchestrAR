package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pinedamg/orchestrAR/internal/adapters/inspect"
)

func cmdStatus(dataDir string, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	return inspect.Status(cwd, dataDir, stdout)
}

func cmdState(dataDir string, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	return inspect.State(cwd, dataDir, stdout)
}

func cmdHealth(dataDir string, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	return inspect.Health(cwd, dataDir, stdout, stderr)
}

func cmdMetrics(dataDir string, stdout io.Writer) int {
	return inspect.Metrics(dataDir, stdout)
}
