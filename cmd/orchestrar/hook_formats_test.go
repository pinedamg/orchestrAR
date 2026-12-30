package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/agentplugins"
	"github.com/pinedamg/orchestrAR/internal/adapters/antigravity"
)

func writeBadConfig(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "orchestrar.toml"), []byte("version = 999\n[invalid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runHookCLI(t *testing.T, dataDir string, args []string, stdin string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	cliArgs := append([]string{"--data-dir", dataDir, "hook"}, args...)
	code := run(cliArgs, strings.NewReader(stdin), &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func TestHookFormatAntigravityContracts(t *testing.T) {
	dataDir := t.TempDir()
	cases := []struct {
		name string
		cmd  string
		want string
	}{
		{"allow", "git status", "allow"},
		{"force_ask", "git push origin main", "force_ask"},
		{"deny", "rm -rf /tmp/x", "deny"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := `{"conversationId":"ag-1","stepIdx":1,"toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"` + tc.cmd + `"}}}`
			code, stdout, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", "antigravity"}, payload)
			if code != 0 {
				t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr)
			}
			var resp antigravity.HookResponse
			if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
				t.Fatalf("invalid json %q: %v", stdout, err)
			}
			if resp.Decision != tc.want {
				t.Fatalf("got %q, want %q (stderr=%s)", resp.Decision, tc.want, stderr)
			}
		})
	}

	t.Run("invalid_config_fail_closed", func(t *testing.T) {
		badRepo := t.TempDir()
		writeBadConfig(t, badRepo)
		payload := `{"conversationId":"ag-bad","cwd":"` + badRepo + `","toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"git status"}}}`
		code, stdout, stderr := runHookCLI(t, dataDir, []string{"--pre"}, payload)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr)
		}
		var resp antigravity.HookResponse
		if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
			t.Fatalf("invalid json %q: %v", stdout, err)
		}
		if resp.Decision != "deny" || resp.Reason == "" {
			t.Fatalf("expected fail-closed JSON deny, got %+v", resp)
		}
	})

	t.Run("panic_recovery_fail_closed", func(t *testing.T) {
		adapter := resolveHostAdapter("antigravity", nil)
		ho := adapter.RenderPrePanic("boom")
		if ho.ExitCode != 0 {
			t.Fatalf("expected exit 0 on antigravity panic, got %d", ho.ExitCode)
		}
		var resp antigravity.HookResponse
		if err := json.Unmarshal(ho.Stdout, &resp); err != nil {
			t.Fatalf("invalid panic json %q: %v", string(ho.Stdout), err)
		}
		if resp.Decision != "deny" || !strings.Contains(resp.Reason, "boom") {
			t.Fatalf("expected JSON deny with panic reason, got %+v", resp)
		}
		if !strings.Contains(ho.Stderr, "recovered panic") {
			t.Fatalf("expected panic notice on stderr, got %q", ho.Stderr)
		}
	})
}

func TestHookFormatClaudeContracts(t *testing.T) {
	dataDir := t.TempDir()
	assertNotExit1 := func(t *testing.T, name string, code int) {
		t.Helper()
		if code == 1 {
			t.Fatalf("%s: claude hook MUST NEVER return exit 1", name)
		}
	}

	t.Run("allow", func(t *testing.T) {
		payload := `{"session_id":"cl-1","tool_name":"Bash","tool_input":{"command":"git status"}}`
		code, stdout, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", "claude"}, payload)
		assertNotExit1(t, "allow", code)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d (out=%q err=%q)", code, stdout, stderr)
		}
	})

	t.Run("force_ask_alias", func(t *testing.T) {
		payload := `{"session_id":"cl-2","tool_name":"Bash","tool_input":{"command":"git push origin main"}}`
		code, stdout, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format=claudecode"}, payload)
		assertNotExit1(t, "force_ask", code)
		if code != 0 {
			t.Fatalf("expected exit 0 for force_ask, got %d (err=%q)", code, stderr)
		}
		var resp struct {
			HookSpecificOutput struct {
				HookEventName            string `json:"hookEventName"`
				PermissionDecision       string `json:"permissionDecision"`
				PermissionDecisionReason string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
			t.Fatalf("invalid claude force_ask json %q: %v", stdout, err)
		}
		if resp.HookSpecificOutput.HookEventName != "PreToolUse" || resp.HookSpecificOutput.PermissionDecision != "ask" {
			t.Fatalf("unexpected hookSpecificOutput: %+v", resp.HookSpecificOutput)
		}
	})

	t.Run("deny", func(t *testing.T) {
		payload := `{"session_id":"cl-3","tool_name":"Bash","tool_input":{"command":"rm -rf /tmp/x"}}`
		code, _, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", "claude"}, payload)
		assertNotExit1(t, "deny", code)
		if code != 2 {
			t.Fatalf("expected exit 2 for claude deny, got %d (err=%q)", code, stderr)
		}
		if strings.TrimSpace(stderr) == "" {
			t.Fatal("expected remediation message on stderr for claude deny")
		}
	})

	t.Run("invalid_config_fail_closed", func(t *testing.T) {
		badRepo := t.TempDir()
		writeBadConfig(t, badRepo)
		payload := `{"session_id":"cl-bad","cwd":"` + badRepo + `","tool_name":"Bash","tool_input":{"command":"git status"}}`
		code, _, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", "claude"}, payload)
		assertNotExit1(t, "invalid_config", code)
		if code != 2 || strings.TrimSpace(stderr) == "" {
			t.Fatalf("expected exit 2 + stderr on invalid config, got code=%d err=%q", code, stderr)
		}
	})

	t.Run("stop_hook_active_short_circuits", func(t *testing.T) {
		badRepo := t.TempDir()
		writeBadConfig(t, badRepo)
		payload := `{"session_id":"cl-stop","cwd":"` + badRepo + `","stop_hook_active":true}`
		code, _, stderr := runHookCLI(t, dataDir, []string{"--stop", "--format", "claude"}, payload)
		assertNotExit1(t, "stop", code)
		if code != 0 {
			t.Fatalf("expected exit 0 when stop_hook_active=true, got %d (err=%q)", code, stderr)
		}
	})

	t.Run("post_tool_use_unlocks_red_lock", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "src", "app_test.go"), []byte("package src\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		postPayload := `{"session_id":"cl-tdd","cwd":"` + repo + `","tool_name":"Bash","tool_input":{"command":"go test ./..."},"tool_response":{"exit_code":1}}`
		code, _, stderr := runHookCLI(t, dataDir, []string{"--post-test", "--format", "claude"}, postPayload)
		assertNotExit1(t, "post_test", code)
		if code != 0 {
			t.Fatalf("expected exit 0 for claude post-test, got %d (err=%q)", code, stderr)
		}
		orig, _ := os.Getwd()
		if err := os.Chdir(repo); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(orig) })
		var out, errBuf bytes.Buffer
		if c := run([]string{"--data-dir", dataDir, "state"}, strings.NewReader(""), &out, &errBuf); c != 0 || !strings.Contains(out.String(), "ACTIVE") {
			t.Fatalf("expected ACTIVE TDD RED-Lock state after claude PostToolUse, got code=%d out=%q", c, out.String())
		}
	})
}

func TestHookFormatAgentPluginsContracts(t *testing.T) {
	dataDir := t.TempDir()
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "orchestrar.toml"), []byte("version = 2\n[tdd]\nred_lock = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		payload string
		want    string
	}{
		{"shell_allow", `{"conversation_id":"ap-1","cwd":"` + repo + `","tool_profile":"shell","tool_name":"run_command","command":"git status"}`, "allow"},
		{"shell_deny", `{"conversation_id":"ap-2","cwd":"` + repo + `","tool_profile":"shell","tool_name":"run_command","command":"rm -rf /tmp/x"}`, "deny"},
		{"file_modify_allow", `{"conversation_id":"ap-3","cwd":"` + repo + `","tool_profile":"file.modify","tool_name":"write_file","file":{"path":"src/a.go","content":"package src\n","exists":false}}`, "allow"},
		{"file_read_ungoverned", `{"conversation_id":"ap-4","cwd":"` + repo + `","tool_profile":"file.read","tool_name":"read_file","file":{"path":"src/a.go"}}`, "allow"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", "agentplugins"}, tc.payload)
			if code != 0 {
				t.Fatalf("expected exit 0, got %d (err=%s)", code, stderr)
			}
			var resp agentplugins.PreResponse
			if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
				t.Fatalf("invalid json %q: %v", stdout, err)
			}
			if resp.Decision != tc.want {
				t.Fatalf("got %q (reason=%q), want %q (stderr=%s)", resp.Decision, resp.Reason, tc.want, stderr)
			}
		})
	}

	t.Run("stop_continuation_active_short_circuits", func(t *testing.T) {
		payload := `{"conversation_id":"ap-stop","cwd":"` + t.TempDir() + `","continuation_active":true}`
		code, stdout, stderr := runHookCLI(t, dataDir, []string{"--stop", "--format", "agentplugins"}, payload)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d (err=%s)", code, stderr)
		}
		if strings.TrimSpace(stdout) != "{}" {
			t.Fatalf("expected {}, got %q", stdout)
		}
	})

	t.Run("invalid_config_fail_closed", func(t *testing.T) {
		badRepo := t.TempDir()
		writeBadConfig(t, badRepo)
		payload := `{"conversation_id":"ap-bad","cwd":"` + badRepo + `","tool_profile":"shell","tool_name":"run_command","command":"git status"}`
		code, stdout, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", "agentplugins"}, payload)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d (err=%s)", code, stderr)
		}
		var resp agentplugins.PreResponse
		if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
			t.Fatalf("invalid json %q: %v", stdout, err)
		}
		if resp.Decision != "deny" || resp.Reason == "" {
			t.Fatalf("expected fail-closed JSON deny, got %+v", resp)
		}
	})
}

func TestHookUnknownFormatPrintsStderrNotice(t *testing.T) {
	dataDir := t.TempDir()
	payload := `{"conversationId":"ag-unk","stepIdx":1,"toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"git status"}}}`
	code, stdout, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", "bogus"}, payload)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr)
	}
	if !strings.Contains(stderr, "unknown") || !strings.Contains(stderr, "bogus") {
		t.Fatalf("expected unknown format notice on stderr, got %q", stderr)
	}
	var resp antigravity.HookResponse
	if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
		t.Fatalf("invalid json %q: %v", stdout, err)
	}
	if resp.Decision != "allow" {
		t.Fatalf("expected fallback antigravity allow, got %+v", resp)
	}
}
