package webui

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func seedWebUITestData(t *testing.T) (repo, dataDir string) {
	t.Helper()
	repo = "/work/orchestrAR"
	dataDir = t.TempDir()
	sink := telemetry.NewJSONLSink(filepath.Join(dataDir, "events.jsonl"), 5)
	entries := []ports.TelemetryEntry{
		{
			SchemaVersion:  2,
			TS:             "2026-12-25T20:00:01Z",
			HookKind:       "pre_write",
			Repo:           "/work/orchestrAR",
			Folder:         "internal/core/app",
			ConversationID: "conv-1111",
			SessionTitle:   "Refactor Dispatcher",
			Provider:       "claude",
			StepIdx:        1,
			ToolCallID:     "tc-1",
			Model:          "gemini-test",
			ToolName:       "edit_file",
			Target:         "internal/core/app/dispatcher.go",
			LinesDelta:     10,
			Rule:           "line_budget",
			Decision:       domain.DecisionDeny,
			Reason:         "exceeds 300 lines",
			LatencyMS:      0.42,
			Evaluated: []ports.HarnessEval{
				{Name: "line_budget", Decision: domain.DecisionDeny, LatencyUS: 180},
			},
		},
		{
			SchemaVersion:  2,
			TS:             "2026-12-25T20:00:05Z",
			HookKind:       "pre_command",
			Repo:           "/work/orchestrAR",
			Folder:         "cmd/orchestrar",
			ConversationID: "conv-2222",
			Provider:       "antigravity",
			StepIdx:        2,
			Target:         "git push origin main",
			Rule:           "shell_safety",
			Decision:       domain.DecisionForceAsk,
			Reason:         "push main",
			LatencyMS:      0.21,
			Evaluated:      []ports.HarnessEval{{Name: "shell_safety", Decision: domain.DecisionForceAsk, LatencyUS: 90}},
		},
		{
			SchemaVersion:  2,
			TS:             "2026-12-25T20:00:10Z",
			HookKind:       "pre_write",
			Repo:           "/work/concierge",
			Folder:         "src/bot",
			ConversationID: "conv-3333",
			Provider:       "codex",
			StepIdx:        3,
			Target:         "src/bot/handler.ts",
			Decision:       domain.DecisionWarn,
			Rule:           "go:gofmt",
			LatencyMS:      0.15,
		},
	}
	for _, e := range entries {
		if err := sink.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	return repo, dataDir
}

func TestWebUIServesAssetsAndFilteredSnapshot(t *testing.T) {
	repo, dataDir := seedWebUITestData(t)
	srv := httptest.NewServer(NewHandler(Options{CWD: repo, DataDir: dataDir}))
	defer srv.Close()

	// Root HTML must expose modern-web-guidance semantics & asset links.
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	html := string(body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("unexpected root response: code=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, want := range []string{
		`<meta name="color-scheme" content="light dark">`,
		"<dialog",
		`closedby="any"`,
		"/assets/styles.css",
		"/assets/app.js",
		"/assets/charts.js",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("index.html missing %q", want)
		}
	}

	for _, asset := range []string{"/assets/styles.css", "/assets/app.js", "/assets/charts.js"} {
		r, err := http.Get(srv.URL + asset)
		if err != nil {
			t.Fatalf("GET %s failed: %v", asset, err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", asset, r.StatusCode)
		}
	}

	// Filtered multi-axis snapshot API.
	r, err := http.Get(srv.URL + "/api/snapshot?repo=orchestrAR&folder=internal/core&session=conv-1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("snapshot status = %d, want 200", r.StatusCode)
	}
	var snap SnapshotResponse
	if err := json.NewDecoder(r.Body).Decode(&snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(snap.Events) != 1 || snap.Events[0].ConversationID != "conv-1111" {
		t.Fatalf("expected 1 filtered event for conv-1111, got %+v", snap.Events)
	}
	if snap.Events[0].Summary == "" {
		t.Fatal("expected non-empty human-readable summary")
	}
	if len(snap.Facets.Repos) < 2 || len(snap.Facets.Folders) < 3 || len(snap.Facets.Sessions) < 3 {
		t.Fatalf("expected global facets populated, got %+v", snap.Facets)
	}
	if len(snap.Series) == 0 {
		t.Fatal("expected time-series buckets populated")
	}

	// Provider filtering, facets.providers, session_options, session_label, by_provider.
	rp, err := http.Get(srv.URL + "/api/snapshot?provider=claude")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rp.Body.Close() }()
	var psnap SnapshotResponse
	if err := json.NewDecoder(rp.Body).Decode(&psnap); err != nil {
		t.Fatalf("decode provider snapshot: %v", err)
	}
	if len(psnap.Events) != 1 || psnap.Events[0].Provider != "claude" || psnap.Events[0].SessionLabel != "Refactor Dispatcher" {
		t.Fatalf("unexpected provider-filtered events: %+v", psnap.Events)
	}
	if len(psnap.Facets.Providers) < 3 || len(psnap.Facets.SessionOptions) < 3 {
		t.Fatalf("expected providers and session_options facets populated, got %+v", psnap.Facets)
	}
	foundLabel := false
	for _, opt := range psnap.Facets.SessionOptions {
		if opt.ID == "conv-1111" && opt.Label == "Refactor Dispatcher" && opt.Provider == "claude" {
			foundLabel = true
		}
	}
	if !foundLabel {
		t.Fatalf("missing expected SessionOption label in %+v", psnap.Facets.SessionOptions)
	}
	if len(psnap.Efficacy.ByProvider) != 1 || psnap.Efficacy.ByProvider[0].Key != "claude" {
		t.Fatalf("expected efficacy.by_provider for claude, got %+v", psnap.Efficacy.ByProvider)
	}
}

func TestWebUISSEStreamEmitsInitialAndLiveUpdate(t *testing.T) {
	repo, dataDir := seedWebUITestData(t)
	srv := httptest.NewServer(NewHandler(Options{CWD: repo, DataDir: dataDir}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/stream?repo=orchestrAR", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", resp.Header.Get("Content-Type"))
	}

	br := bufio.NewReader(resp.Body)
	firstData, err := readNextSSESnapshot(br)
	if err != nil {
		t.Fatalf("read initial SSE frame: %v", err)
	}
	var s1 SnapshotResponse
	if err := json.Unmarshal([]byte(firstData), &s1); err != nil {
		t.Fatalf("decode initial SSE JSON: %v", err)
	}
	if len(s1.Events) != 2 {
		t.Fatalf("expected 2 initial orchestrAR events, got %d", len(s1.Events))
	}

	// Append a new orchestrAR event and expect a pushed SSE update.
	sink := telemetry.NewJSONLSink(filepath.Join(dataDir, "events.jsonl"), 5)
	if err := sink.Record(ports.TelemetryEntry{
		SchemaVersion:  2,
		TS:             "2026-12-25T20:01:00Z",
		HookKind:       "pre_write",
		Repo:           "/work/orchestrAR",
		Folder:         "internal/adapters/webui",
		ConversationID: "conv-1111",
		StepIdx:        9,
		Target:         "internal/adapters/webui/server.go",
		Decision:       domain.DecisionAllow,
		LatencyMS:      0.09,
	}); err != nil {
		t.Fatal(err)
	}

	secondData, err := readNextSSESnapshot(br)
	if err != nil {
		t.Fatalf("read updated SSE frame: %v", err)
	}
	var s2 SnapshotResponse
	if err := json.Unmarshal([]byte(secondData), &s2); err != nil {
		t.Fatalf("decode updated SSE JSON: %v", err)
	}
	if len(s2.Events) != 3 {
		t.Fatalf("expected 3 events after live append, got %d", len(s2.Events))
	}
}

func readNextSSESnapshot(br *bufio.Reader) (string, error) {
	isSnapshot := false
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return "", err
		}
		line = strings.TrimSpace(line)
		if line == "event: snapshot" {
			isSnapshot = true
			continue
		}
		if isSnapshot && strings.HasPrefix(line, "data: ") {
			return strings.TrimPrefix(line, "data: "), nil
		}
	}
}

func TestWebUIAccessibilityMarkup(t *testing.T) {
	repo, dataDir := seedWebUITestData(t)
	srv := httptest.NewServer(NewHandler(Options{CWD: repo, DataDir: dataDir}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	html := string(body)

	for _, want := range []string{
		`<h1 class="brand-title">`,
		`role="tablist"`,
		`role="tab"`,
		`aria-controls="view-overview"`,
		`role="tabpanel"`,
		`id="chart-throughput" class="telemetry-canvas" role="img"`,
		`id="chart-latency" class="telemetry-canvas" role="img"`,
		`<meta name="description"`,
		`rel="icon"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("index.html missing accessibility/SEO markup %q", want)
		}
	}
}
