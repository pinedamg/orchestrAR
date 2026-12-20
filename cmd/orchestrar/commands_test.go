package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
)

func TestHookPreCommandDenyAndForceAsk(t *testing.T) {
	t.Setenv("PLUGIN_DATA", t.TempDir())
	cases := []struct {
		name string
		cmd  string
		want string
	}{
		{"safe", "git status", "allow"},
		{"deny rm", "rm -rf /tmp/x", "deny"},
		{"deny no-verify", "git commit --no-verify -m hi", "deny"},
		{"force ask push main", "git push origin main", "force_ask"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := `{"conversationId":"c1","stepIdx":1,"toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"` + tc.cmd + `"}}}`
			var out, errBuf bytes.Buffer
			code := run([]string{"hook", "--pre"}, strings.NewReader(payload), &out, &errBuf)
			if code != 0 {
				t.Fatalf("expected exit 0, got %d", code)
			}
			var resp antigravity.HookResponse
			if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
				t.Fatalf("invalid json %q: %v", out.String(), err)
			}
			if resp.Decision != tc.want {
				t.Fatalf("got %q, want %q (stderr=%s)", resp.Decision, tc.want, errBuf.String())
			}
		})
	}
}

func TestInitAndSyncCommands(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	if code := run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}
	if code := run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatal("expected second init without --force to fail")
	}
	if code := run([]string{"sync"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("sync failed: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".agents", "rules", "orchestrar-code-as-recipe.md")); err != nil {
		t.Fatalf("expected synced rule file: %v", err)
	}
}
