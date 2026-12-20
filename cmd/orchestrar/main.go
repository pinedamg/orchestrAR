package main

import (
	"fmt"
	"os"
)

// Version is overridden at build time via -ldflags.
var Version = "v2.0.0-dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func runUsage(stderr *os.File) int {
	_, _ = fmt.Fprintln(stderr, "Usage: orchestrar <hook --pre | check [paths...] | sync | init [--force] | version>")
	return 1
}
