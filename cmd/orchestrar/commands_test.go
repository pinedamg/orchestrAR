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

func TestHookPostTestAlwaysOutputsEmptyJSONAndUnlocksRedLock(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "src", "app_test.go"), []byte("package src\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	postPayload := `{"conversationId":"c-tdd","stepIdx":2,"cwd":"` + repo + `","error":"exit status 1","toolCall":{"id":"t2","name":"run_command","args":{"CommandLine":"go test ./..."}}}`
	var out, errBuf bytes.Buffer
	code := run([]string{"--data-dir", dataDir, "hook", "--post-test"}, strings.NewReader(postPayload), &out, &errBuf)
	if code != 0 || out.String() != "{}\n" {
		t.Fatalf("expected exit 0 and {}\n, got code=%d out=%q err=%s", code, out.String(), errBuf.String())
	}

	// Verify state command sees ACTIVE TDD RED-Lock.
	orig, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	out.Reset()
	if c := run([]string{"--data-dir", dataDir, "state"}, strings.NewReader(""), &out, &errBuf); c != 0 || !strings.Contains(out.String(), "ACTIVE") {
		t.Fatalf("expected ACTIVE state, got code=%d out=%q", c, out.String())
	}

	out.Reset()
	if c := run([]string{"--data-dir", dataDir, "metrics"}, strings.NewReader(""), &out, &errBuf); c != 0 || !strings.Contains(out.String(), "total_events:") {
		t.Fatalf("expected metrics output, got code=%d out=%q", c, out.String())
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
