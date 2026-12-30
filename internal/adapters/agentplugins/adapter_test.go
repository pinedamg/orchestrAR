package agentplugins

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestParsePreToolUseProfiles(t *testing.T) {
	dir := t.TempDir()
	existingPath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(existingPath, []byte("package main\nfunc old() {}\n"), 0o600); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	t.Run("file.modify maps to EventPreWrite", func(t *testing.T) {
		raw := []byte(`{
			"conversation_id": "ap-1",
			"cwd": "` + dir + `",
			"tool_profile": "file.modify",
			"tool_name": "edit_file",
			"file": {"path": "main.go", "content": "package main\nfunc main() {}\n", "exists": true}
		}`)
		ev, ok, err := ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("expected ok=true err=nil, got ok=%v err=%v", ok, err)
		}
		if ev.Kind != domain.EventPreWrite || ev.VirtualFile == nil || ev.VirtualFile.Path != "main.go" || ev.VirtualFile.ProspectiveLines != 2 || ev.VirtualFile.ExistingLines != 2 {
			t.Fatalf("unexpected event: %+v vf=%+v", ev, ev.VirtualFile)
		}
	})

	t.Run("shell maps to EventPreCommand", func(t *testing.T) {
		raw := []byte(`{
			"conversation_id": "ap-2",
			"cwd": "` + dir + `",
			"tool_profile": "shell",
			"tool_name": "bash",
			"command": "rm -rf /tmp/x",
			"is_daemon": false
		}`)
		ev, ok, err := ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("expected ok=true err=nil, got ok=%v err=%v", ok, err)
		}
		if ev.Kind != domain.EventPreCommand || ev.Command != "rm -rf /tmp/x" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	})

	for _, profile := range []string{"file.read", "mcp", "web.fetch", "web.search"} {
		t.Run("non-governed profile "+profile, func(t *testing.T) {
			raw := []byte(`{"tool_profile":"` + profile + `"}`)
			_, ok, err := ParsePreToolUse(raw)
			if err != nil || ok {
				t.Fatalf("expected ok=false err=nil for %s, got ok=%v err=%v", profile, ok, err)
			}
		})
	}
}

func TestRenderPreResponseMapping(t *testing.T) {
	var stderr bytes.Buffer
	if r := RenderPreResponse(domain.DenyDecision("r", "no"), &stderr); r.Decision != "deny" || r.Reason != "no" {
		t.Fatalf("unexpected deny: %+v", r)
	}
	if r := RenderPreResponse(domain.ForceAskDecision("r", "check"), &stderr); r.Decision != "ask" {
		t.Fatalf("expected force_ask mapped to portable ask, got %+v", r)
	}
	if r := RenderPreResponse(domain.WarnDecision("r", "heads up"), &stderr); r.Decision != "allow" || !strings.Contains(stderr.String(), "heads up") {
		t.Fatalf("expected warn mapped to allow with stderr notice, got %+v stderr=%q", r, stderr.String())
	}
	if r := RenderPreResponse(domain.AllowDecision("r"), &stderr); r.Decision != "allow" {
		t.Fatalf("unexpected allow: %+v", r)
	}
}

func TestParseAndRenderStop(t *testing.T) {
	raw := []byte(`{"conversation_id":"ap-s","cwd":"/tmp/ws","termination_reason":"NO_TOOL_CALL","continuation_active":true}`)
	p, err := ParseStop(raw)
	if err != nil {
		t.Fatalf("ParseStop error: %v", err)
	}
	if p.ConversationID != "ap-s" || !p.ContinuationActive || p.TerminationReason != "NO_TOOL_CALL" {
		t.Fatalf("unexpected stop payload: %+v", p)
	}
	cont := RenderStopResponse("continue", "fix tests")
	if cont.Decision != "continue" || cont.Reason != "fix tests" {
		t.Fatalf("unexpected continue resp: %+v", cont)
	}
	stop := RenderStopResponse("", "")
	if stop.Decision != "" || stop.Reason != "" {
		t.Fatalf("unexpected stop resp: %+v", stop)
	}
}

func TestAdapterContract(t *testing.T) {
	t.Run("Stop continuation_active short-circuits", func(t *testing.T) {
		a := NewAdapter()
		req, err := a.ParseStop([]byte(`{"conversation_id":"c1","cwd":"/ws","continuation_active":true}`))
		if err != nil {
			t.Fatalf("ParseStop error: %v", err)
		}
		if !req.ShortCircuit || !req.ContinuationActive {
			t.Fatalf("expected ShortCircuit=true, got %+v", req)
		}
	})

	t.Run("force_ask degrades to deny when nativeAsk disabled", func(t *testing.T) {
		a := NewAdapter(WithNativeAsk(false))
		out := a.RenderPreDecision(domain.ForceAskDecision("r", "confirm"))
		if out.ExitCode != 0 {
			t.Fatalf("expected exit 0, got %d", out.ExitCode)
		}
		var resp PreResponse
		if err := json.Unmarshal(out.Stdout, &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if resp.Decision != "deny" || !strings.Contains(strings.ToLower(resp.Reason), "confirm") {
			t.Fatalf("expected degraded deny with confirmation guidance, got %+v", resp)
		}
	})

	t.Run("payload supports_ask false degrades force_ask to deny", func(t *testing.T) {
		a := NewAdapter()
		raw := []byte(`{"conversation_id":"c2","cwd":"/ws","tool_profile":"shell","command":"rm -rf x","capabilities":{"supports_ask":false}}`)
		if _, ok, err := a.ParsePreToolUse(raw); err != nil || !ok {
			t.Fatalf("ParsePreToolUse ok=%v err=%v", ok, err)
		}
		out := a.RenderPreDecision(domain.ForceAskDecision("r", "confirm"))
		var resp PreResponse
		if err := json.Unmarshal(out.Stdout, &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if resp.Decision != "deny" {
			t.Fatalf("expected deny when supports_ask=false, got %+v", resp)
		}
	})

	t.Run("panic fails closed with exit 0 JSON deny", func(t *testing.T) {
		a := NewAdapter()
		out := a.RenderPrePanic("boom")
		if out.ExitCode != 0 || !strings.Contains(out.Stderr, "boom") {
			t.Fatalf("unexpected panic output: %+v", out)
		}
		var resp PreResponse
		if err := json.Unmarshal(out.Stdout, &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if resp.Decision != "deny" {
			t.Fatalf("expected deny JSON on panic, got %+v", resp)
		}
	})

	t.Run("PostToolUse and SessionStart", func(t *testing.T) {
		a := NewAdapter()
		ev, ok, err := a.ParsePostToolUse([]byte(`{"conversation_id":"c3","cwd":"/ws","tool_profile":"shell","command":"go test","error":"fail"}`))
		if err != nil || !ok || ev.Kind != domain.EventPostCommand || ev.ToolError != "fail" {
			t.Fatalf("unexpected post event: %+v ok=%v err=%v", ev, ok, err)
		}
		se, err := a.ParseSessionStart([]byte(`{"conversation_id":"c4","cwd":"/ws","model":"gpt-5"}`))
		if err != nil || se.Kind != domain.EventSessionStart || se.ModelName != "gpt-5" {
			t.Fatalf("unexpected session event: %+v err=%v", se, err)
		}
	})
}

func TestManifests(t *testing.T) {
	pm := BuildPluginManifest("2.0.0")
	rawPM, err := json.Marshal(pm)
	if err != nil {
		t.Fatalf("marshal plugin manifest: %v", err)
	}
	if !strings.Contains(string(rawPM), PluginSchemaURL) {
		t.Fatalf("expected $schema %s in plugin manifest: %s", PluginSchemaURL, string(rawPM))
	}
	if strings.Contains(string(rawPM), "mcpServers") {
		t.Fatalf("plugin manifest must NOT contain mcpServers: %s", string(rawPM))
	}

	hm := BuildHooksManifest("/usr/local/bin/orchestrar")
	rawHM, err := json.Marshal(hm)
	if err != nil {
		t.Fatalf("marshal hooks manifest: %v", err)
	}
	if !strings.Contains(string(rawHM), HooksSchemaURL) || !strings.Contains(string(rawHM), "--format agentplugins") {
		t.Fatalf("unexpected hooks manifest: %s", string(rawHM))
	}

	codex := BuildCodexHooks("/usr/local/bin/orchestrar")
	if len(codex["PreToolUse"]) == 0 || len(codex["Stop"]) == 0 || len(codex["SessionStart"]) == 0 {
		t.Fatalf("expected Codex PreToolUse, Stop, and SessionStart hooks, got %+v", codex)
	}
	if len(hm.Hooks["SessionStart"]) == 0 {
		t.Fatalf("expected SessionStart in portable hooks manifest, got %+v", hm.Hooks)
	}
	hmSpaced := BuildHooksManifest("/opt/my tools/orchestrar")
	if !strings.HasPrefix(hmSpaced.Hooks["PreToolUse"][0].Command, `"/opt/my tools/orchestrar"`) {
		t.Fatalf("expected quoted binPath, got %q", hmSpaced.Hooks["PreToolUse"][0].Command)
	}
}

func TestRawCodexPayloadCompat(t *testing.T) {
	a := NewAdapter()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nvar x = 1\n"), 0o600)

	rawShell := []byte(`{"session_id":"cx-1","cwd":"` + dir + `","transcript_path":"/home/u/.codex/t.jsonl","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`)
	ev, ok, err := a.ParsePreToolUse(rawShell)
	if err != nil || !ok || ev.Kind != domain.EventPreCommand || ev.ConversationID != "cx-1" || ev.Provider != "codex" {
		t.Fatalf("unexpected raw codex shell event: %+v ok=%v err=%v", ev, ok, err)
	}

	rawEdit := []byte(`{"session_id":"cx-2","cwd":"` + dir + `","tool_name":"Edit","tool_input":{"file_path":"a.go","old_string":"var x = 1","new_string":"var x = 1\nvar y = 2"}}`)
	evEdit, ok, err := a.ParsePreToolUse(rawEdit)
	if err != nil || !ok || evEdit.Kind != domain.EventPreWrite || evEdit.VirtualFile == nil || !evEdit.VirtualFile.Exists || evEdit.VirtualFile.ProspectiveLines != 3 {
		t.Fatalf("unexpected raw codex edit event: %+v vf=%+v ok=%v err=%v", evEdit, evEdit.VirtualFile, ok, err)
	}

	rawPost := []byte(`{"session_id":"cx-3","cwd":"` + dir + `","tool_name":"Bash","tool_input":{"command":"go test"},"tool_response":{"exit_code":1}}`)
	evPost, ok, err := a.ParsePostToolUse(rawPost)
	if err != nil || !ok || evPost.Kind != domain.EventPostCommand || !strings.Contains(evPost.ToolError, "exit_code=1") {
		t.Fatalf("unexpected raw codex post event: %+v ok=%v err=%v", evPost, ok, err)
	}

	req, err := a.ParseStop([]byte(`{"session_id":"cx-4","cwd":"` + dir + `","stop_hook_active":true}`))
	if err != nil || req.ConversationID != "cx-4" || !req.ContinuationActive || !req.ShortCircuit {
		t.Fatalf("unexpected raw codex stop req: %+v err=%v", req, err)
	}
}

func TestDegradedForceAskNoDoubleWrap(t *testing.T) {
	a := NewAdapter(WithNativeAsk(false))
	d := domain.Decision{
		Kind:   domain.DecisionForceAsk,
		Rule:   "shell_safety",
		Reason: domain.FormatRemediation("shell_safety", "confirm push", "ask user"),
	}
	out := a.RenderPreDecision(d)
	var resp PreResponse
	if err := json.Unmarshal(out.Stdout, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if strings.Count(resp.Reason, "[shell_safety]") != 1 {
		t.Fatalf("expected single [shell_safety] prefix, got %q", resp.Reason)
	}
}
