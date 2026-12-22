package report

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/adapters/telemetry"
	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestBuildReportAndRenderMarkdownHTML(t *testing.T) {
	repo := t.TempDir()
	dataDir := t.TempDir()
	tp := filepath.Join(t.TempDir(), "transcript.jsonl")

	hugeContent := strings.Repeat("x", 75*1024)
	lines := []string{
		`{"step_index":1,"type":"PLANNER_RESPONSE","model":"gemini-4-hydrogen-high","input_tokens":2000,"cache_read_tokens":8000,"output_tokens":500}`,
		`{"step_index":2,"type":"GENERIC","content":"` + hugeContent + `"}`,
		`{"step_index":3,"type":"PLANNER_RESPONSE","model":"gemini-3-flash","input_tokens":1000,"cache_read_tokens":1000,"output_tokens":250}`,
	}
	if err := os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sink := telemetry.NewJSONLSink(filepath.Join(dataDir, "events.jsonl"), 1)
	entries := []ports.TelemetryEntry{
		{TS: "2026-12-21T00:00:01Z", Repo: repo, ConversationID: "conv-1", StepIdx: 1, Rule: "", Decision: domain.DecisionAllow, LatencyMS: 1.0},
		{TS: "2026-12-21T00:00:02Z", Repo: repo, ConversationID: "conv-1", StepIdx: 2, Rule: "tdd_red_lock", Decision: domain.DecisionDeny, Reason: "blocked <script>alert(1)</script>", LatencyMS: 2.5},
		{TS: "2026-12-21T00:00:03Z", Repo: repo, ConversationID: "conv-1", StepIdx: 3, Rule: "shell_safety", Decision: domain.DecisionForceAsk, Reason: "git push origin main", LatencyMS: 5.0},
		{TS: "2026-12-21T00:00:04Z", Repo: repo, ConversationID: "other-conv", StepIdx: 1, Rule: "line_budget", Decision: domain.DecisionDeny, Reason: "ignored other conv", LatencyMS: 9.0},
	}
	for _, e := range entries {
		if err := sink.Record(e); err != nil {
			t.Fatal(err)
		}
	}

	rep, err := BuildReport(repo, dataDir, "conv-1", tp, false)
	if err != nil {
		t.Fatalf("BuildReport error: %v", err)
	}
	if rep.Transcript.InputTokens != 3000 || rep.Transcript.CacheReadTokens != 9000 || rep.Transcript.OutputTokens != 750 {
		t.Fatalf("unexpected token totals: %+v", rep.Transcript)
	}
	if rep.Transcript.TotalTokens != 12750 {
		t.Fatalf("got TotalTokens=%d, want 12750", rep.Transcript.TotalTokens)
	}
	if rep.Transcript.CacheHitPct != 75.0 {
		t.Fatalf("got CacheHitPct=%.2f, want 75.0", rep.Transcript.CacheHitPct)
	}
	if len(rep.Transcript.Models) != 2 {
		t.Fatalf("got %d models, want 2", len(rep.Transcript.Models))
	}
	if rep.TotalHookEvents != 3 || rep.AllowCount != 1 || rep.DenyCount != 1 || rep.ForceAskCount != 1 {
		t.Fatalf("unexpected event counts: total=%d allow=%d deny=%d force_ask=%d", rep.TotalHookEvents, rep.AllowCount, rep.DenyCount, rep.ForceAskCount)
	}
	if rep.RuleCounts["tdd_red_lock"] != 1 || rep.RuleCounts["shell_safety"] != 1 {
		t.Fatalf("unexpected rule counts: %+v", rep.RuleCounts)
	}
	if rep.P50MS != 2.5 || rep.MaxMS != 5.0 {
		t.Fatalf("unexpected latency stats: p50=%.2f max=%.2f", rep.P50MS, rep.MaxMS)
	}

	var md bytes.Buffer
	if err := RenderMarkdown(&md, rep); err != nil {
		t.Fatalf("RenderMarkdown error: %v", err)
	}
	mdOut := md.String()
	for _, want := range []string{"12750", "75.0%", "gemini-4-hydrogen-high", "tdd_red_lock", "shell_safety"} {
		if !strings.Contains(mdOut, want) {
			t.Fatalf("expected markdown to contain %q, got:\n%s", want, mdOut)
		}
	}

	var htmlBuf bytes.Buffer
	if err := RenderHTML(&htmlBuf, rep); err != nil {
		t.Fatalf("RenderHTML error: %v", err)
	}
	htmlOut := htmlBuf.String()
	if !strings.Contains(htmlOut, "<!DOCTYPE html>") {
		t.Fatalf("expected <!DOCTYPE html> in HTML output")
	}
	if strings.Contains(htmlOut, "<script>alert(1)</script>") || !strings.Contains(htmlOut, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("expected HTML output to escape raw <script> tag")
	}
}
