package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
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

func TestCheckCatchesHexagonalArchitectureViolation(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "internal", "core", "domain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "orchestrar.toml"), []byte("version = 2\n[architecture]\npreset = \"hexagonal\"\n[languages.go]\nenabled = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badGo := "package domain\n\nimport \"github.com/example/adapters/db\"\n\nvar _ = db.Open\n"
	if err := os.WriteFile(filepath.Join(repo, "internal", "core", "domain", "bad.go"), []byte(badGo), 0o644); err != nil {
		t.Fatal(err)
	}

	orig, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	code := run([]string{"--data-dir", dataDir, "check", "internal"}, strings.NewReader(""), &out, &errBuf)
	if code == 0 || !strings.Contains(errBuf.String(), "arch_layers") {
		t.Fatalf("expected check to fail with arch_layers violation, got code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
}

func TestInitWithPresetFlag(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	if code := run([]string{"init", "--preset", "hexagonal"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init --preset hexagonal failed: %s", errBuf.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, "orchestrar.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `preset = "hexagonal"`) {
		t.Fatalf("expected preset = \"hexagonal\" in orchestrar.toml, got:\n%s", string(raw))
	}
	if code := run([]string{"init", "--preset", "invalid-preset", "--force"}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatal("expected unknown preset to fail")
	}
}

func TestReportCommandMarkdownAndHTML(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	tp := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(tp, []byte(`{"step_index":1,"type":"PLANNER_RESPONSE","model":"gemini-4-hydrogen-high","input_tokens":500,"cache_read_tokens":1500,"output_tokens":100}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	htmlPath := filepath.Join(t.TempDir(), "report.html")

	orig, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	code := run([]string{"--data-dir", dataDir, "report", "--transcript", tp, "--conversation", "conv-1", "--html", htmlPath}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("report failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "2100") {
		t.Fatalf("expected markdown stdout with total tokens 2100, got:\n%s", out.String())
	}
	htmlBytes, err := os.ReadFile(htmlPath)
	if err != nil || !strings.Contains(string(htmlBytes), "<!DOCTYPE html>") {
		t.Fatalf("expected valid HTML output at %s: err=%v", htmlPath, err)
	}
}

func TestHookPreFailClosedOnBrokenShellSyntax(t *testing.T) {
	t.Setenv("PLUGIN_DATA", t.TempDir())
	payload := `{"conversationId":"c-ast","stepIdx":1,"toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"if then fi (("}}}`
	var out, errBuf bytes.Buffer
	code := run([]string{"hook", "--pre"}, strings.NewReader(payload), &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 for fail-closed hook, got %d", code)
	}
	var resp antigravity.HookResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json %q: %v", out.String(), err)
	}
	if resp.Decision != "deny" || !strings.Contains(resp.Reason, "Remediation:") {
		t.Fatalf("expected fail-closed deny with remediation, got %+v", resp)
	}
}

func TestHookPreFailClosedOnInvalidConfig(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	badToml := "version = 2\n[stop]\nmax_retries = 99\n"
	if err := os.WriteFile(filepath.Join(repo, "orchestrar.toml"), []byte(badToml), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := `{"conversationId":"c-cfg","stepIdx":1,"cwd":"` + repo + `","toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"git status"}}}`
	var out, errBuf bytes.Buffer
	code := run([]string{"--data-dir", dataDir, "hook", "--pre"}, strings.NewReader(payload), &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 for invalid config fail-closed, got %d", code)
	}
	var resp antigravity.HookResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json %q: %v", out.String(), err)
	}
	if resp.Decision != "deny" || !strings.Contains(resp.Reason, "max_retries") {
		t.Fatalf("expected fail-closed deny mentioning max_retries, got %+v", resp)
	}
}

func TestFilterAndWatchMissingFlagValues(t *testing.T) {
	cases := [][]string{
		{"events", "--repo"},
		{"events", "--provider"},
		{"watch", "--repo"},
		{"watch", "--provider"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := run(args, strings.NewReader(""), &out, &errBuf)
			if code == 0 {
				t.Fatalf("expected non-zero exit for %v", args)
			}
			if !strings.Contains(errBuf.String(), "requires a value") {
				t.Fatalf("expected 'requires a value' for %v, got stderr=%q", args, errBuf.String())
			}
		})
	}
}

func TestStopHookVerifierRunsInRepoRootNotProcessCWD(t *testing.T) {
	repo := t.TempDir()
	otherDir := t.TempDir()
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "internal", "core", "domain"), 0o755); err != nil {
		t.Fatal(err)
	}
	toml := "version = 2\n[stop]\nenabled = true\nmax_retries = 2\n[architecture]\npreset = \"hexagonal\"\n[languages.go]\nenabled = false\n"
	if err := os.WriteFile(filepath.Join(repo, "orchestrar.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	badGo := "package domain\n\nimport \"github.com/example/adapters/db\"\n\nvar _ = db.Open\n"
	if err := os.WriteFile(filepath.Join(repo, "internal", "core", "domain", "bad.go"), []byte(badGo), 0o644); err != nil {
		t.Fatal(err)
	}
	// Init git repo and stage/leave bad.go modified so CollectGitChanges finds it.
	if err := initGitRepoForTest(repo); err != nil {
		t.Fatal(err)
	}
	orig, _ := os.Getwd()
	if err := os.Chdir(otherDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	payload := `{"conversationId":"stop-cwd","cwd":"` + repo + `","terminationReason":"NO_TOOL_CALL"}`
	var out, errBuf bytes.Buffer
	code := run([]string{"--data-dir", dataDir, "hook", "--stop"}, strings.NewReader(payload), &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (err=%s)", code, errBuf.String())
	}
	var resp antigravity.StopResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json %q: %v", out.String(), err)
	}
	if resp.Decision != "continue" || !strings.Contains(resp.Reason, "arch_layers") {
		t.Fatalf("expected stop verifier to detect arch_layers in repoRoot, got %+v (stderr=%s)", resp, errBuf.String())
	}
}

func initGitRepoForTest(dir string) error {
	cmd := exec.Command("git", "init")
	cmd.Dir = dir
	return cmd.Run()
}
