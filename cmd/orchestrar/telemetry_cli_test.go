package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestHookSessionStartAndStopRecordTelemetry(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "orchestrar.toml"), []byte("version = 2\n[telemetry]\nenabled = true\n[stop]\nenabled = true\nmax_retries = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ssPayload := `{"conversationId":"conv-ss","cwd":"` + repo + `","modelName":"gemini-test","workspacePaths":["` + repo + `"]}`
	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", dataDir, "hook", "--session-start"}, strings.NewReader(ssPayload), &out, &errBuf); code != 0 {
		t.Fatalf("session-start failed: code=%d err=%s", code, errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected {} from session-start, got %q", out.String())
	}

	stopPayload := `{"conversationId":"conv-ss","cwd":"` + repo + `","terminationReason":"NO_TOOL_CALL","executionNum":0}`
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--data-dir", dataDir, "hook", "--stop"}, strings.NewReader(stopPayload), &out, &errBuf); code != 0 {
		t.Fatalf("stop hook failed: code=%d err=%s", code, errBuf.String())
	}

	entries, err := telemetry.ReadEvents(telemetry.EventsPath(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	var sawSS, sawStop bool
	for _, e := range entries {
		if e.HookKind == "session_start" && e.Model == "gemini-test" && e.Summary != "" {
			sawSS = true
		}
		if e.HookKind == "stop" && e.Summary != "" {
			sawStop = true
		}
	}
	if !sawSS {
		t.Fatalf("expected session_start telemetry entry, got %+v", entries)
	}
	if !sawStop {
		t.Fatalf("expected stop telemetry entry, got %+v", entries)
	}
}

func TestUnlockAndModeRecordCLIAuditTelemetry(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "orchestrar.toml"), []byte("version = 2\n[telemetry]\nenabled = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	orig, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", dataDir, "unlock", "--ttl", "5m"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("unlock failed: %s", errBuf.String())
	}
	if code := run([]string{"--data-dir", dataDir, "mode", "fix"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("mode fix failed: %s", errBuf.String())
	}

	entries, err := telemetry.ReadEvents(telemetry.EventsPath(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	var sawUnlock, sawMode bool
	for _, e := range entries {
		if e.HookKind == "cli_audit" && e.BypassKind == "unlock_lease" {
			sawUnlock = true
		}
		if e.HookKind == "cli_audit" && e.BypassKind == "mode_fix" {
			sawMode = true
		}
	}
	if !sawUnlock || !sawMode {
		t.Fatalf("expected unlock and mode_fix cli_audit events, got %+v", entries)
	}
}

func TestEventsAndEfficacyCLICommands(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	sink := telemetry.NewJSONLSink(telemetry.EventsPath(dataDir), 5)
	_ = sink.Record(entryForTest("/work/orchestrAR", "internal/core/app", "conv-alpha", "line_budget", domain.DecisionDeny, 0.4))
	_ = sink.Record(entryForTest("/work/orchestrAR", "cmd/orchestrar", "conv-beta", "shell_safety", domain.DecisionAllow, 0.2))

	orig, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", dataDir, "events", "--repo", "orchestrAR", "--folder", "internal/core", "--session", "conv-a"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("events text failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "orchestrAR") || !strings.Contains(out.String(), "internal/core/app") {
		t.Fatalf("unexpected human events output:\n%s", out.String())
	}

	out.Reset()
	if code := run([]string{"--data-dir", dataDir, "events", "--repo", "orchestrAR", "--json"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("events json failed: code=%d err=%s", code, errBuf.String())
	}
	var arr []map[string]any
	if err := json.Unmarshal(out.Bytes(), &arr); err != nil {
		t.Fatalf("invalid events json: %v (%s)", err, out.String())
	}
	if len(arr) != 2 {
		t.Fatalf("expected 2 filtered json events, got %d", len(arr))
	}

	out.Reset()
	if code := run([]string{"--data-dir", dataDir, "efficacy", "--json"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("efficacy json failed: code=%d err=%s", code, errBuf.String())
	}
	var eff map[string]any
	if err := json.Unmarshal(out.Bytes(), &eff); err != nil {
		t.Fatalf("invalid efficacy json: %v (%s)", err, out.String())
	}
	for _, key := range []string{"recovery_rate_pct", "liveness", "by_repo", "by_folder", "by_session"} {
		if _, ok := eff[key]; !ok {
			t.Fatalf("missing key %q in efficacy json: %s", key, out.String())
		}
	}
}

func entryForTest(repo, folder, conv, rule string, dec domain.DecisionKind, lat float64) ports.TelemetryEntry {
	return ports.TelemetryEntry{
		SchemaVersion:  ports.TelemetrySchemaVersion,
		TS:             "2026-12-25T20:00:00Z",
		HookKind:       "pre_write",
		Repo:           repo,
		Folder:         folder,
		ConversationID: conv,
		StepIdx:        1,
		Rule:           rule,
		Decision:       dec,
		LatencyMS:      lat,
		Evaluated:      []ports.HarnessEval{{Name: rule, Decision: dec, LatencyUS: int64(lat * 1000)}},
	}
}
