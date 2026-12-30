package antigravity

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestParsePreToolUseCommand(t *testing.T) {
	raw := []byte(`{
		"conversationId": "c-1",
		"stepIdx": 4,
		"cwd": "/tmp/ws",
		"toolCall": {"id": "t-1", "name": "run_command", "args": {"CommandLine": "rm -rf /", "IsDaemon": false}}
	}`)
	ev, ok, err := ParsePreToolUse(raw)
	if err != nil || !ok {
		t.Fatalf("expected ok=true err=nil, got ok=%v err=%v", ok, err)
	}
	if ev.Kind != domain.EventPreCommand || ev.Command != "rm -rf /" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestVirtualFileWriteAndEdits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc a() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	vf := BuildVirtualFile(ToolEditFile, map[string]any{
		"Path": path,
		"Edits": []any{
			map[string]any{"Target": "func a() {}", "Replacement": "func a() {\n\tprintln(1)\n}"},
		},
	}, dir)

	if !vf.Exists || vf.ExistingLines != 3 || vf.ProspectiveLines != 5 {
		t.Fatalf("unexpected line counts: %+v", vf)
	}
	if !strings.Contains(vf.Content, "println(1)") {
		t.Fatalf("expected updated content, got %q", vf.Content)
	}
}

func TestRenderHookResponseMapsWarnToAllow(t *testing.T) {
	var stderr bytes.Buffer
	resp := RenderHookResponse(domain.WarnDecision("gofmt", "not formatted"), &stderr)
	if resp.Decision != "allow" {
		t.Fatalf("expected warn mapped to allow, got %q", resp.Decision)
	}
	if !strings.Contains(stderr.String(), "not formatted") {
		t.Fatalf("expected warning on stderr, got %q", stderr.String())
	}
}

func TestParsePostToolUse(t *testing.T) {
	raw := []byte(`{
		"conversationId": "c-2",
		"stepIdx": 5,
		"cwd": "/tmp/ws",
		"error": "exit status 1",
		"toolCall": {"id": "t-2", "name": "run_command", "args": {"CommandLine": "go test ./..."}}
	}`)
	ev, ok, err := ParsePostToolUse(raw)
	if err != nil || !ok {
		t.Fatalf("expected ok=true err=nil, got ok=%v err=%v", ok, err)
	}
	if ev.Kind != domain.EventPostCommand || ev.ToolError != "exit status 1" || ev.Command != "go test ./..." {
		t.Fatalf("unexpected post event: %+v", ev)
	}
}

func TestParseStop(t *testing.T) {
	raw := []byte(`{
		"conversationId": "c-stop",
		"cwd": "/tmp/ws",
		"executionNum": 2,
		"terminationReason": "NO_TOOL_CALL",
		"error": "",
		"fullyIdle": true,
		"continuationActive": true
	}`)
	p, err := ParseStop(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.ConversationID != "c-stop" || p.ExecutionNum != 2 || p.TerminationReason != "NO_TOOL_CALL" || !p.FullyIdle || !p.ContinuationActive {
		t.Fatalf("unexpected stop payload: %+v", p)
	}
}

func TestMultiReplaceAndWorkspaceFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte("package main\nfunc a() {}\nfunc b() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vf := BuildVirtualFile(ToolMultiReplaceFileContent, map[string]any{
		"TargetFile": path,
		"ReplacementChunks": []any{
			map[string]any{"TargetContent": "func a() {}", "ReplacementContent": "func a() {\n}", "AllowMultiple": false},
			map[string]any{"TargetContent": "func b() {}", "ReplacementContent": "func b() {\n}", "AllowMultiple": false},
		},
	}, dir)
	if vf.ProspectiveLines != 5 {
		t.Fatalf("expected 5 prospective lines, got %+v", vf)
	}
	raw := []byte(`{"conversationId":"c-ws","workspacePaths":["` + dir + `"],"toolCall":{"id":"t-1","name":"run_command","args":{"CommandLine":"echo hi"}}}`)
	ev, ok, err := ParsePreToolUse(raw)
	if err != nil || !ok || ev.CWD != dir {
		t.Fatalf("expected workspacePaths fallback CWD=%q, got %+v ok=%v err=%v", dir, ev, ok, err)
	}
}
