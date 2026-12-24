package agentplugins

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestParsePreToolUseProfiles(t *testing.T) {
	t.Run("file.modify maps to EventPreWrite", func(t *testing.T) {
		raw := []byte(`{
			"conversation_id": "ap-1",
			"cwd": "/tmp/ws",
			"tool_profile": "file.modify",
			"tool_name": "edit_file",
			"file": {"path": "src/main.go", "content": "package main\nfunc main() {}\n", "exists": true}
		}`)
		ev, ok, err := ParsePreToolUse(raw)
		if err != nil || !ok {
			t.Fatalf("expected ok=true err=nil, got ok=%v err=%v", ok, err)
		}
		if ev.Kind != domain.EventPreWrite || ev.VirtualFile == nil || ev.VirtualFile.Path != "src/main.go" || ev.VirtualFile.ProspectiveLines != 2 {
			t.Fatalf("unexpected event: %+v vf=%+v", ev, ev.VirtualFile)
		}
	})

	t.Run("shell maps to EventPreCommand", func(t *testing.T) {
		raw := []byte(`{
			"conversation_id": "ap-2",
			"cwd": "/tmp/ws",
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
