package inspect

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/state"
	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestInspectStatusStateHealthMetrics(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()

	// Seed state and telemetry.
	store := state.NewFileStore(dataDir)
	if err := store.Save(ports.SessionState{
		RepoRoot:       repo,
		ConversationID: "conv-inspect",
		TDD:            &ports.TDDState{RedAtUnix: time.Now().Unix(), Command: "go test ./...", Error: "fail"},
		Breaker:        &ports.BreakerState{StagnantCount: 1, LastDigest: "d1"},
	}); err != nil {
		t.Fatal(err)
	}

	sink := telemetry.NewJSONLSink(filepath.Join(dataDir, "events.jsonl"), 1)
	for _, d := range []domain.DecisionKind{domain.DecisionAllow, domain.DecisionDeny} {
		if err := sink.Record(ports.TelemetryEntry{
			TS:        "2026-12-20T00:00:00Z",
			Repo:      repo,
			Rule:      "test_rule",
			Decision:  d,
			LatencyMS: 1.5,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var buf, errBuf bytes.Buffer
	if code := Status(repo, dataDir, &buf); code != 0 || !strings.Contains(buf.String(), "tdd_red_lock") {
		t.Fatalf("unexpected Status output (code=%d): %s", code, buf.String())
	}

	buf.Reset()
	if code := State(repo, dataDir, &buf); code != 0 || !strings.Contains(buf.String(), "ACTIVE") {
		t.Fatalf("unexpected State output (code=%d): %s", code, buf.String())
	}

	buf.Reset()
	if code := Metrics(dataDir, &buf); code != 0 || !strings.Contains(buf.String(), "allow=1 deny=1") {
		t.Fatalf("unexpected Metrics output (code=%d): %s", code, buf.String())
	}

	// Health with empty PATH and missing tools should fail if go/gofmt aren't found,
	// or succeed when real PATH is active.
	buf.Reset()
	errBuf.Reset()
	if code := Health(repo, dataDir, &buf, &errBuf); code != 0 {
		t.Fatalf("expected Health to pass with Go in PATH/fallback: out=%s err=%s", buf.String(), errBuf.String())
	}

	// Verify plugin_data check actually cleaned up temp file.
	entries, _ := os.ReadDir(dataDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".health-") {
			t.Fatalf("health check left temp file behind: %s", e.Name())
		}
	}
}
