package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHookRecordsProviderInTelemetry(t *testing.T) {
	cases := []struct {
		name         string
		format       string
		payload      string
		wantProvider string
	}{
		{
			name:         "antigravity",
			format:       "antigravity",
			payload:      `{"conversationId":"agy-1","stepIdx":1,"cwd":"` + t.TempDir() + `","toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"git status"}}}`,
			wantProvider: `"provider":"antigravity"`,
		},
		{
			name:         "claude",
			format:       "claude",
			payload:      `{"session_id":"cl-1","cwd":"` + t.TempDir() + `","tool_name":"Bash","tool_input":{"command":"git status"}}`,
			wantProvider: `"provider":"claude"`,
		},
		{
			name:         "codex",
			format:       "codex",
			payload:      `{"conversation_id":"cdx-1","cwd":"` + t.TempDir() + `","tool_profile":"shell","tool_name":"shell","command":"git status"}`,
			wantProvider: `"provider":"codex"`,
		},
		{
			name:         "agentplugins",
			format:       "agentplugins",
			payload:      `{"conversation_id":"ap-1","cwd":"` + t.TempDir() + `","tool_profile":"shell","tool_name":"shell","command":"git status"}`,
			wantProvider: `"provider":"agentplugins"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			code, _, stderr := runHookCLI(t, dataDir, []string{"--pre", "--format", tc.format}, tc.payload)
			if code != 0 {
				t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr)
			}
			raw, err := os.ReadFile(filepath.Join(dataDir, "events.jsonl"))
			if err != nil {
				t.Fatalf("events.jsonl missing for %s", tc.name)
			}
			if !strings.Contains(string(raw), tc.wantProvider) {
				t.Fatalf("expected %s in events.jsonl, got:\n%s", tc.wantProvider, string(raw))
			}
		})
	}
}
