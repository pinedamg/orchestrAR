package telemetry

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestReadIncrementalAndInvalidation(t *testing.T) {
	dataDir := t.TempDir()
	eventsPath := EventsPath(dataDir)
	sink := NewJSONLSink(eventsPath, 5)

	for i := 0; i < 3; i++ {
		if err := sink.Record(ports.TelemetryEntry{
			SchemaVersion:  2,
			TS:             "2026-12-25T10:00:00Z",
			Repo:           "/work/repo",
			Folder:         "internal/core",
			ConversationID: "conv-inc",
			StepIdx:        i + 1,
			Decision:       domain.DecisionAllow,
		}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := ReadIncremental(dataDir)
	if err != nil {
		t.Fatalf("first ReadIncremental failed: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 events, got %d", len(got))
	}
	if _, err := os.Stat(filepath.Join(dataDir, "events.cache.json")); err != nil {
		t.Fatalf("expected events.cache.json created: %v", err)
	}

	for i := 3; i < 5; i++ {
		if err := sink.Record(ports.TelemetryEntry{
			SchemaVersion:  2,
			TS:             "2026-12-25T10:01:00Z",
			Repo:           "/work/repo",
			Folder:         "internal/core",
			ConversationID: "conv-inc",
			StepIdx:        i + 1,
			Decision:       domain.DecisionDeny,
			Rule:           "line_budget",
		}); err != nil {
			t.Fatal(err)
		}
	}

	got, err = ReadIncremental(dataDir)
	if err != nil {
		t.Fatalf("second ReadIncremental failed: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("expected 5 events after append, got %d", len(got))
	}

	// Truncate and rewrite with 1 new event; cache must invalidate cleanly.
	single := `{"v":2,"ts":"2026-12-25T12:00:00Z","repo":"/work/new","decision":"allow","latency_ms":0.1}` + "\n"
	if err := os.WriteFile(eventsPath, []byte(single), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = ReadIncremental(dataDir)
	if err != nil {
		t.Fatalf("post-truncate ReadIncremental failed: %v", err)
	}
	if len(got) != 1 || got[0].Repo != "/work/new" {
		t.Fatalf("expected invalidated cache to read 1 new event, got %+v", got)
	}
}

func TestCompactRotated(t *testing.T) {
	dataDir := t.TempDir()
	rotated := EventsPath(dataDir) + ".1"
	payload := `{"ts":"2026-12-24T00:00:00Z","decision":"allow","latency_ms":0.2}` + "\n"
	if err := os.WriteFile(rotated, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}

	archivePath, err := CompactRotated(dataDir)
	if err != nil {
		t.Fatalf("CompactRotated failed: %v", err)
	}
	if !strings.HasSuffix(archivePath, ".jsonl.gz") {
		t.Fatalf("expected .jsonl.gz archive, got %q", archivePath)
	}
	if _, err := os.Stat(rotated); !os.IsNotExist(err) {
		t.Fatalf("expected rotated file removed, got err=%v", err)
	}

	f, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gr.Close() }()
	raw, err := io.ReadAll(gr)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != payload {
		t.Fatalf("decompressed mismatch: got %q want %q", string(raw), payload)
	}
}

func BenchmarkJSONLSinkRecord(b *testing.B) {
	path := filepath.Join(b.TempDir(), "bench.jsonl")
	sink := NewJSONLSink(path, 50)
	entry := ports.TelemetryEntry{
		SchemaVersion:  2,
		TS:             "2026-12-25T21:30:00.123456Z",
		HookKind:       "pre_write",
		Repo:           "/work/orchestrAR",
		Folder:         "internal/core/app",
		ConversationID: "bench-conv-001",
		StepIdx:        12,
		ToolCallID:     "toolu_bench_1",
		Model:          "gemini-test",
		ToolName:       "edit_file",
		Target:         "internal/core/app/dispatcher.go",
		LinesDelta:     8,
		ContentHash:    "abcdef012345",
		Decision:       domain.DecisionAllow,
		LatencyMS:      0.12,
		Summary:        "Edited internal/core/app/dispatcher.go (+8 lines) -> Allowed",
		Evaluated: []ports.HarnessEval{
			{Name: "line_budget", Decision: domain.DecisionAllow, LatencyUS: 18},
			{Name: "tdd_red_lock", Decision: domain.DecisionAllow, LatencyUS: 25},
			{Name: "anti_cheat_guard", Decision: domain.DecisionAllow, LatencyUS: 31},
			{Name: "arch_layers", Decision: domain.DecisionAllow, LatencyUS: 22},
		},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := sink.Record(entry); err != nil {
			b.Fatal(err)
		}
	}
}
