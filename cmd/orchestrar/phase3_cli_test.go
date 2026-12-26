package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/webui"
)

func TestUIUnknownFlagFails(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"ui", "--unknown-flag"}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected non-zero exit code for unknown flag, out=%q", out.String())
	}
	if !strings.Contains(errBuf.String(), "unknown") {
		t.Fatalf("expected error message mentioning unknown flag, got %q", errBuf.String())
	}
}

func TestUIServeEphemeralPortShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	var out bytes.Buffer
	err := webui.Serve(ctx, webui.Options{
		Addr:    "127.0.0.1:0",
		CWD:     t.TempDir(),
		DataDir: t.TempDir(),
	}, &out)
	if err != nil {
		t.Fatalf("webui.Serve failed: %v", err)
	}
	if !strings.Contains(out.String(), "http://127.0.0.1:") {
		t.Fatalf("expected listening URL in output, got %q", out.String())
	}
}
