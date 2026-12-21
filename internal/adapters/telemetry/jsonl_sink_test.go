package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestJSONLSinkRecordAndReadBackwardCompatible(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	// Seed a legacy Phase 1 line without "repo" or "conversation_id".
	legacy := `{"ts":"2026-12-20T00:00:00Z","rule":"","decision":"allow","latency_ms":0.2}` + "\n"
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	sink := NewJSONLSink(path, 1)
	err := sink.Record(ports.TelemetryEntry{
		TS:             "2026-12-20T00:01:00Z",
		Repo:           "/tmp/my-repo",
		ConversationID: "conv-1",
		StepIdx:        2,
		Rule:           "line_budget",
		Decision:       domain.DecisionDeny,
		Reason:         "file too long",
		LatencyMS:      1.25,
	})
	if err != nil {
		t.Fatalf("record failed: %v", err)
	}

	entries, err := ReadEvents(path)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].Repo != "" || entries[1].Repo != "/tmp/my-repo" {
		t.Fatalf("unexpected repo fields: %+v", entries)
	}

	raw, _ := os.ReadFile(path)
	var second ports.TelemetryEntry
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatalf("invalid json line: %v", err)
	}
}
