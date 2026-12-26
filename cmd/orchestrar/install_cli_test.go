package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCLISetsUpDirs(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	binDir := filepath.Join(tmp, "bin")
	dataDir := filepath.Join(tmp, "data")

	var out, errBuf bytes.Buffer
	code := run([]string{
		"--data-dir", dataDir,
		"install",
		"--plugin-dir", pluginDir,
		"--bin-dir", binDir,
	}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stdout=%q stderr=%q", code, out.String(), errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "sidecars", "dashboard", "sidecar.json")); err != nil {
		t.Fatalf("expected sidecar.json installed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(binDir, "orchestrar")); err != nil {
		t.Fatalf("expected CLI symlink created: %v", err)
	}
	if !strings.Contains(out.String(), pluginDir) {
		t.Fatalf("expected pluginDir in output, got %q", out.String())
	}
}

func TestResolveUIAddrRespectsSidecarPortEnv(t *testing.T) {
	t.Setenv("ANTIGRAVITY_SIDECAR_WEB_PORT", "54321")

	addr, err := resolveUIAddr(nil)
	if err != nil {
		t.Fatalf("resolveUIAddr(nil) failed: %v", err)
	}
	if addr != "127.0.0.1:54321" {
		t.Fatalf("expected 127.0.0.1:54321 from env, got %q", addr)
	}

	addr, err = resolveUIAddr([]string{"--port", "4999"})
	if err != nil {
		t.Fatalf("resolveUIAddr(--port 4999) failed: %v", err)
	}
	if addr != "127.0.0.1:4999" {
		t.Fatalf("expected explicit --port override 127.0.0.1:4999, got %q", addr)
	}

	addr, err = resolveUIAddr([]string{"--addr=127.0.0.1:4888"})
	if err != nil {
		t.Fatalf("resolveUIAddr(--addr) failed: %v", err)
	}
	if addr != "127.0.0.1:4888" {
		t.Fatalf("expected explicit --addr override 127.0.0.1:4888, got %q", addr)
	}

	if _, err := resolveUIAddr([]string{"--bogus"}); err == nil {
		t.Fatalf("expected error on unknown flag")
	}
}
