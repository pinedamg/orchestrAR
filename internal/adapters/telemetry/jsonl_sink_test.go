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

func TestJSONLSinkRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	sink := NewJSONLSink(path, 1)

	err := sink.Record(ports.TelemetryEntry{
		TS:             "2026-12-20T00:00:00Z",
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

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got ports.TelemetryEntry
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &got); err != nil {
		t.Fatalf("invalid json line: %v", err)
	}
	if got.Rule != "line_budget" || got.Decision != domain.DecisionDeny {
		t.Fatalf("unexpected entry: %+v", got)
	}
}
