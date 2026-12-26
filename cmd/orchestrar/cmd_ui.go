package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/pinedamg/orchestrAR/internal/adapters/webui"
)

func resolveUIAddr(args []string) (string, error) {
	addr := webui.DefaultAddr
	if port := strings.TrimSpace(os.Getenv("ANTIGRAVITY_SIDECAR_WEB_PORT")); port != "" {
		addr = "127.0.0.1:" + port
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--addr" && i+1 < len(args):
			addr = args[i+1]
			i++
		case strings.HasPrefix(a, "--addr="):
			addr = strings.TrimPrefix(a, "--addr=")
		case a == "--port" && i+1 < len(args):
			addr = "127.0.0.1:" + args[i+1]
			i++
		case strings.HasPrefix(a, "--port="):
			addr = "127.0.0.1:" + strings.TrimPrefix(a, "--port=")
		default:
			return "", fmt.Errorf("unknown ui flag %q", a)
		}
	}
	return addr, nil
}

func cmdUI(args []string, dataDir string, stdout, stderr io.Writer) int {
	addr, err := resolveUIAddr(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "getwd: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := webui.Serve(ctx, webui.Options{
		Addr:    addr,
		CWD:     cwd,
		DataDir: dataDir,
	}, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "ui: %v\n", err)
		return 1
	}
	return 0
}
