package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/hookio"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestAdapterName(t *testing.T) {
	a := NewAdapter()
	if got := a.Name(); got != "claude" {
		t.Fatalf("expected name %q, got %q", "claude", got)
	}
}

func TestParsePreToolUse(t *testing.T) {
	a := NewAdapter()
	dir := t.TempDir()
	target := filepath.Join(dir, "main.go")
	if err := os.WriteFile(target, []byte("package main\nfunc a() {}\nfunc b() {}\n"), 0o600); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	t.Run("Bash maps to EventPreCommand", func(t *testing.T) {
		raw := []byte(`{"session_id":"s1","transcript_path":"/t","cwd":"` + dir + `","tool_use_id":"tu1","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`)
		ev, ok, err := a.ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if ev.Kind != domain.EventPreCommand || ev.Command != "go test ./..." || ev.IsDaemon {
			t.Fatalf("unexpected event: %+v", ev)
		}
		if ev.ConversationID != "s1" || ev.ToolCallID != "tu1" || ev.TranscriptPath != "/t" {
			t.Fatalf("unexpected meta: %+v", ev)
		}
	})

	t.Run("Monitor sets IsDaemon true", func(t *testing.T) {
		raw := []byte(`{"conversation_id":"c1","cwd":"` + dir + `","tool_name":"Monitor","tool_input":{"command":"tail -f app.log"}}`)
		ev, ok, err := a.ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if ev.Kind != domain.EventPreCommand || !ev.IsDaemon || ev.ConversationID != "c1" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	})

	t.Run("Write reads existing file and counts prospective lines", func(t *testing.T) {
		raw := []byte(`{"session_id":"s2","cwd":"` + dir + `","tool_name":"Write","tool_input":{"file_path":"` + target + `","content":"package main\n"}}`)
		ev, ok, err := a.ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if ev.Kind != domain.EventPreWrite || ev.VirtualFile == nil {
			t.Fatalf("expected pre_write with virtual file, got %+v", ev)
		}
		if !ev.VirtualFile.Exists || ev.VirtualFile.ExistingLines != 3 || ev.VirtualFile.ProspectiveLines != 1 {
			t.Fatalf("unexpected virtual file: %+v", ev.VirtualFile)
		}
	})

	t.Run("Edit applies string replacement", func(t *testing.T) {
		raw := []byte(`{"session_id":"s3","cwd":"` + dir + `","tool_name":"Edit","tool_input":{"file_path":"main.go","old_string":"func a() {}","new_string":"func a() {\n\tprintln(1)\n}","replace_all":false}}`)
		ev, ok, err := a.ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if ev.VirtualFile == nil || !ev.VirtualFile.Exists || ev.VirtualFile.ExistingLines != 3 || ev.VirtualFile.ProspectiveLines != 5 {
			t.Fatalf("unexpected virtual file: %+v", ev.VirtualFile)
		}
	})

	t.Run("MultiEdit applies edits sequentially", func(t *testing.T) {
		raw := []byte(`{"session_id":"s4","cwd":"` + dir + `","tool_name":"MultiEdit","tool_input":{"file_path":"main.go","edits":[{"old_string":"func a() {}","new_string":"func a() {\n}"},{"old_string":"func b() {}","new_string":"func b() {\n}"}]}}`)
		ev, ok, err := a.ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		if ev.VirtualFile == nil || ev.VirtualFile.ProspectiveLines != 5 {
			t.Fatalf("unexpected virtual file: %+v", ev.VirtualFile)
		}
	})

	t.Run("non-governed Read returns ok=false", func(t *testing.T) {
		raw := []byte(`{"session_id":"s5","cwd":"` + dir + `","tool_name":"Read","tool_input":{"file_path":"main.go"}}`)
		_, ok, err := a.ParsePreToolUse(raw)
		if err != nil || ok {
			t.Fatalf("expected ok=false err=nil, got ok=%v err=%v", ok, err)
		}
	})
}

func TestParsePostToolUse(t *testing.T) {
	a := NewAdapter()
	cases := []struct {
		name    string
		raw     string
		wantErr string
	}{
		{
			name:    "exit_code nonzero",
			raw:     `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"go test"},"tool_response":{"exit_code":1}}`,
			wantErr: "exit_code=1",
		},
		{
			name:    "is_error true",
			raw:     `{"session_id":"s1","tool_name":"Monitor","tool_input":{"command":"watch"},"tool_response":{"is_error":true}}`,
			wantErr: "tool_error",
		},
		{
			name:    "top-level error string",
			raw:     `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"bad"},"error":"boom"}`,
			wantErr: "boom",
		},
		{
			name:    "interrupted true",
			raw:     `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"sleep 99"},"tool_response":{"interrupted":true}}`,
			wantErr: "interrupted",
		},
		{
			name:    "clean run has empty error",
			raw:     `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"go test"},"tool_response":{"exit_code":0,"is_error":false}}`,
			wantErr: "",
		},
		{
			name:    "camelCase exitCode nonzero",
			raw:     `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"go test"},"tool_response":{"exitCode":2}}`,
			wantErr: "exit_code=2",
		},
		{
			name:    "camelCase isError true",
			raw:     `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"go test"},"tool_response":{"isError":true}}`,
			wantErr: "tool_error",
		},
		{
			name:    "string tool_response error",
			raw:     `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"go test"},"tool_response":"Error: command exited with code 1"}`,
			wantErr: "Error: command exited with code 1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, ok, err := a.ParsePostToolUse([]byte(tc.raw))
			if err != nil || !ok {
				t.Fatalf("ok=%v err=%v", ok, err)
			}
			if ev.Kind != domain.EventPostCommand {
				t.Fatalf("expected EventPostCommand, got %s", ev.Kind)
			}
			if tc.wantErr == "" && ev.ToolError != "" {
				t.Fatalf("expected empty ToolError, got %q", ev.ToolError)
			}
			if tc.wantErr != "" && !strings.Contains(ev.ToolError, tc.wantErr) {
				t.Fatalf("expected ToolError containing %q, got %q", tc.wantErr, ev.ToolError)
			}
		})
	}
}

func TestRenderPreDecisionsNeverExitOne(t *testing.T) {
	a := NewAdapter()

	decisions := []domain.Decision{
		domain.AllowDecision("r"),
		domain.WarnDecision("r", "careful"),
		domain.ForceAskDecision("r", "confirm rm"),
		domain.DenyDecision("r", "blocked"),
		domain.DenyWithRemediation("r", "missing test", "write test first"),
	}
	for _, d := range decisions {
		out := a.RenderPreDecision(d)
		if out.ExitCode == 1 {
			t.Fatalf("decision %s returned forbidden exit code 1", d.Kind)
		}
	}

	if out := a.RenderPreDecision(domain.AllowDecision("r")); out.ExitCode != 0 || len(out.Stdout) != 0 || out.Stderr != "" {
		t.Fatalf("unexpected allow output: %+v", out)
	}
	if out := a.RenderPreDecision(domain.WarnDecision("r", "heads up")); out.ExitCode != 0 || !strings.Contains(out.Stderr, "heads up") {
		t.Fatalf("unexpected warn output: %+v", out)
	}

	askOut := a.RenderPreDecision(domain.ForceAskDecision("r", "confirm rm"))
	if askOut.ExitCode != 0 {
		t.Fatalf("expected force_ask exit 0, got %d", askOut.ExitCode)
	}
	var askPayload struct {
		HookSpecificOutput struct {
			HookEventName            string `json:"hookEventName"`
			PermissionDecision       string `json:"permissionDecision"`
			PermissionDecisionReason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(askOut.Stdout, &askPayload); err != nil {
		t.Fatalf("invalid force_ask stdout JSON %q: %v", string(askOut.Stdout), err)
	}
	h := askPayload.HookSpecificOutput
	if h.HookEventName != "PreToolUse" || h.PermissionDecision != "ask" || h.PermissionDecisionReason == "" {
		t.Fatalf("unexpected force_ask payload: %+v", askPayload)
	}

	denyOut := a.RenderPreDecision(domain.DenyDecision("tdd", "no red test"))
	if denyOut.ExitCode != 2 || len(denyOut.Stdout) != 0 || !strings.Contains(denyOut.Stderr, "[tdd]") {
		t.Fatalf("unexpected deny output: %+v", denyOut)
	}

	panicOut := a.RenderPrePanic("kaboom")
	if panicOut.ExitCode != 2 || !strings.Contains(panicOut.Stderr, "kaboom") {
		t.Fatalf("unexpected panic output: %+v", panicOut)
	}
}

func TestStopAndSessionStart(t *testing.T) {
	a := NewAdapter()
	req, err := a.ParseStop([]byte(`{"session_id":"s1","cwd":"/ws","stop_hook_active":true}`))
	if err != nil {
		t.Fatalf("ParseStop error: %v", err)
	}
	if req.ConversationID != "s1" || !req.ContinuationActive || !req.ShortCircuit {
		t.Fatalf("unexpected stop request: %+v", req)
	}
	if out := a.RenderStopResult(hookio.StopResult{}); out.ExitCode != 0 {
		t.Fatalf("expected exit 0 on allow stop, got %+v", out)
	}
	if out := a.RenderStopResult(hookio.StopResult{Decision: "continue", Reason: "tests red"}); out.ExitCode != 2 || !strings.Contains(out.Stderr, "tests red") {
		t.Fatalf("expected exit 2 + stderr on continue stop, got %+v", out)
	}

	ev, err := a.ParseSessionStart([]byte(`{"session_id":"ss1","transcript_path":"/t","cwd":"/ws","model":"claude-sonnet-4"}`))
	if err != nil {
		t.Fatalf("ParseSessionStart error: %v", err)
	}
	if ev.Kind != domain.EventSessionStart || ev.ConversationID != "ss1" || ev.ModelName != "claude-sonnet-4" {
		t.Fatalf("unexpected session start event: %+v", ev)
	}
	banner := a.RenderSessionBanner("hello")
	if banner.ExitCode != 0 || !strings.Contains(string(banner.Stdout), `"systemMessage":"hello"`) {
		t.Fatalf("unexpected banner output: %+v", banner)
	}
}

func TestConfigBuilders(t *testing.T) {
	hooks := BuildSettingsHooks("/usr/local/bin/orchestrar")
	pre := hooks["PreToolUse"]
	if len(pre) != 2 {
		t.Fatalf("expected 2 PreToolUse entries, got %d", len(pre))
	}
	if pre[0]["matcher"] != "Bash|Monitor" || pre[1]["matcher"] != "Edit|Write|MultiEdit" {
		t.Fatalf("unexpected matchers: %+v", pre)
	}
	if len(hooks["SessionStart"]) == 0 {
		t.Fatalf("expected SessionStart hook registered, got %+v", hooks)
	}
	spaced := BuildSettingsHooks("/opt/my tools/orchestrar")
	spacedPre := spaced["PreToolUse"][0]["hooks"].([]map[string]any)[0]["command"].(string)
	if !strings.HasPrefix(spacedPre, `"/opt/my tools/orchestrar"`) {
		t.Fatalf("expected quoted binPath, got %q", spacedPre)
	}
	rawHooks, err := json.Marshal(hooks)
	if err != nil {
		t.Fatalf("marshal hooks: %v", err)
	}
	if !strings.Contains(string(rawHooks), `"onFailure":"block"`) {
		t.Fatalf("expected onFailure:block in hooks JSON: %s", string(rawHooks))
	}

	manifest := BuildPluginManifest("2.0.0")
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if strings.Contains(string(rawManifest), "$schema") {
		t.Fatalf("Claude plugin manifest must NOT contain $schema: %s", string(rawManifest))
	}
}
