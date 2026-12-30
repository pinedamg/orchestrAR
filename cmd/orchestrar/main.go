package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Version is overridden at build time via -ldflags.
var Version = "v2.0.0-dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	dataDir, rest := extractDataDir(args)
	if len(rest) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: orchestrar [--data-dir <dir>] <hook [--format antigravity|claude|codex|agentplugins] --session-start [--banner]|--pre|--post-test|--stop | check [paths...] | sync | init [--preset <name>] [--force] | install [--host antigravity|claude|codex|all] [--preset default|min|medium|max|custom] [--harnesses csv|all|none] [--plugin-dir <dir>] [--bin-dir <dir>] [--force-config] | configure [--local] [--preset default|min|medium|max|custom] [--harnesses csv|all|none] | uninstall [--host antigravity|claude|codex|all] [--plugin-dir <dir>] [--bin-dir <dir>] | unlock [--ttl 15m] | mode <normal|fix> | status | state | health | metrics | events [--repo X] [--folder Y] [--session Z] [--provider P] [--decision D] [--rule R] [--limit N] [--json] | efficacy [--repo X] [--folder Y] [--session Z] [--provider P] [--json] | watch [--repo X] [--folder Y] [--session Z] [--provider P] [--once] | ui [--addr 127.0.0.1:4319 | --port 4319] | telemetry compact | report [--conversation <id>] [--transcript <path>] [--html <path>] [--artifact <dir>] [--quota] | version>")
		return 1
	}

	switch rest[0] {
	case "hook":
		return cmdHook(rest[1:], dataDir, stdin, stdout, stderr)
	case "check":
		return cmdCheck(rest[1:], dataDir, stdout, stderr)
	case "sync":
		return cmdSync(stdout, stderr)
	case "init":
		return cmdInit(rest[1:], stdout, stderr)
	case "install":
		return cmdInstall(rest[1:], dataDir, stdout, stderr)
	case "configure", "config":
		return cmdConfigure(rest[1:], stdout, stderr)
	case "uninstall":
		return cmdUninstall(rest[1:], stdout, stderr)
	case "unlock":
		return cmdUnlock(rest[1:], dataDir, stdout, stderr)
	case "mode":
		return cmdMode(rest[1:], dataDir, stdout, stderr)
	case "status":
		return cmdStatus(dataDir, stdout, stderr)
	case "state":
		return cmdState(dataDir, stdout, stderr)
	case "health":
		return cmdHealth(dataDir, stdout, stderr)
	case "metrics":
		return cmdMetrics(dataDir, stdout)
	case "events":
		return cmdEvents(rest[1:], dataDir, stdout, stderr)
	case "efficacy":
		return cmdEfficacy(rest[1:], dataDir, stdout, stderr)
	case "watch":
		return cmdWatch(rest[1:], dataDir, stdout, stderr)
	case "ui":
		return cmdUI(rest[1:], dataDir, stdout, stderr)
	case "telemetry":
		return cmdTelemetry(rest[1:], dataDir, stdout, stderr)
	case "report":
		return cmdReport(rest[1:], dataDir, stdout, stderr)
	case "version":
		_, _ = fmt.Fprintf(stdout, "orchestrar %s\n", Version)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n", rest[0])
		return 1
	}
}

func extractDataDir(args []string) (string, []string) {
	var dataDir string
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--data-dir" && i+1 < len(args) {
			dataDir = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(a, "--data-dir=") {
			dataDir = strings.TrimPrefix(a, "--data-dir=")
			continue
		}
		rest = append(rest, a)
	}
	return dataDir, rest
}
