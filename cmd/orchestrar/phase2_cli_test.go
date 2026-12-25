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

func TestHookSessionStartZeroTokenBanner(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	tomlCfg := "version = 2\n[telemetry]\nenabled = true\n[ui]\nsession_banner = true\n"
	if err := os.WriteFile(filepath.Join(repo, "orchestrar.toml"), []byte(tomlCfg), 0o644); err != nil {
		t.Fatal(err)
	}

	payload := `{"conversationId":"conv-banner","cwd":"` + repo + `","modelName":"gemini-test"}`
	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", dataDir, "hook", "--session-start"}, strings.NewReader(payload), &out, &errBuf); code != 0 {
		t.Fatalf("session-start banner failed: code=%d err=%s", code, errBuf.String())
	}

	var resp struct {
		InjectSteps []struct {
			SystemMessage struct {
				SystemMessage string            `json:"systemMessage"`
				Metadata      map[string]string `json:"metadata"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid session-start banner json %q: %v", out.String(), err)
	}
	if len(resp.InjectSteps) != 1 {
		t.Fatalf("expected 1 injected step, got %+v", resp)
	}
	sm := resp.InjectSteps[0].SystemMessage
	if sm.SystemMessage != "" {
		t.Fatalf("expected zero-token empty systemMessage, got %q", sm.SystemMessage)
	}
	md := sm.Metadata["user_markdown"]
	if !strings.Contains(md, "orchestrAR") || !strings.Contains(md, "line_budget") {
		t.Fatalf("expected user_markdown to contain guardrails summary, got %q", md)
	}

	// Also verify --banner works without [ui].session_banner enabled.
	repoNoBanner := t.TempDir()
	out.Reset()
	payloadNo := `{"conversationId":"conv-flag","cwd":"` + repoNoBanner + `","modelName":"gemini-test"}`
	if code := run([]string{"--data-dir", dataDir, "hook", "--session-start", "--banner"}, strings.NewReader(payloadNo), &out, &errBuf); code != 0 {
		t.Fatalf("session-start --banner failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "user_markdown") {
		t.Fatalf("expected user_markdown with --banner flag, got %q", out.String())
	}
}

func TestReportArtifactAndWatchOnceCLI(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	artDir := t.TempDir()

	sink := telemetry.NewJSONLSink(telemetry.EventsPath(dataDir), 5)
	_ = sink.Record(ports.TelemetryEntry{
		SchemaVersion:  2,
		TS:             "2026-12-25T20:10:00Z",
		HookKind:       "pre_write",
		Repo:           "/work/orchestrAR",
		Folder:         "internal/core/app",
		ConversationID: "conv-art",
		StepIdx:        4,
		Target:         "internal/core/app/dispatcher.go",
		Rule:           "line_budget",
		Decision:       domain.DecisionDeny,
		Reason:         "too long",
		LatencyMS:      0.35,
		Evaluated:      []ports.HarnessEval{{Name: "line_budget", Decision: domain.DecisionDeny, LatencyUS: 120}},
	})

	orig, _ := os.Getwd()
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", dataDir, "report", "--artifact", artDir}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("report --artifact failed: code=%d err=%s", code, errBuf.String())
	}
	artPath := filepath.Join(artDir, "orchestrar-governance.md")
	raw, err := os.ReadFile(artPath)
	if err != nil {
		t.Fatalf("expected artifact file %s: %v", artPath, err)
	}
	content := string(raw)
	for _, want := range []string{"```mermaid", "Efficacy", "internal/core/app", "Blocked by line_budget"} {
		if !strings.Contains(content, want) {
			t.Fatalf("artifact missing %q:\n%s", want, content)
		}
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--data-dir", dataDir, "watch", "--once", "--repo", "orchestrAR"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("watch --once failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "orchestrAR") || !strings.Contains(out.String(), "line_budget") {
		t.Fatalf("unexpected watch --once output:\n%s", out.String())
	}
}
