package webui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func TestBuildSeriesCountsOnlyExplicitInterventions(t *testing.T) {
	entries := []ports.TelemetryEntry{
		{TS: "2026-12-25T20:00:01Z", Decision: domain.DecisionAllow, LatencyMS: 1.0},
		{TS: "2026-12-25T20:00:02Z", Decision: "", LatencyMS: 2.0},
		{TS: "2026-12-25T20:00:03Z", Decision: "unknown", LatencyMS: 3.0},
		{TS: "2026-12-25T20:00:04Z", Decision: domain.DecisionDeny, LatencyMS: 4.0},
		{TS: "2026-12-25T20:00:05Z", Decision: domain.DecisionForceAsk, LatencyMS: 5.0},
		{TS: "2026-12-25T20:00:06Z", Decision: domain.DecisionWarn, LatencyMS: 6.0},
	}
	series := buildSeries(entries)
	allow, hits := 0, 0
	for _, b := range series {
		allow += b.Allow
		hits += b.Interventions
	}
	if allow != 1 || hits != 3 {
		t.Fatalf("expected allow=1 interventions=3 (ignoring empty/unknown decisions), got allow=%d interventions=%d series=%+v", allow, hits, series)
	}
}

func TestWebUIAssetsArgentinaPaletteAndFixes(t *testing.T) {
	cssBytes, err := os.ReadFile(filepath.Join("assets", "styles.css"))
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	for _, want := range []string{
		"#74ACDF", "#1F6FB2", "#F6B40E", "#B77900",
		"#0B1320", "#132033", "#263B57", "#9BB2C9",
		`:root[data-theme="dark"]`, `:root[data-theme="light"]`,
		".wf-bar.warn", ".wf-bar.force_ask",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("styles.css missing %q", want)
		}
	}

	jsBytes, err := os.ReadFile(filepath.Join("assets", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	js := string(jsBytes)
	for _, want := range []string{
		"$('f-decision').value = ''",
		"$('f-decision').value = state.filters.decision",
		"dataset.sig",
		"full ? 6 : 5",
		"full ? 5 : 4",
		"ev.preventDefault()",
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js missing %q", want)
		}
	}

	chartBytes, err := os.ReadFile(filepath.Join("assets", "charts.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(chartBytes), "ctx.arc(") {
		t.Fatal("charts.js missing single-bucket point marker ctx.arc(...)")
	}

	htmlBytes, err := os.ReadFile(filepath.Join("assets", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(htmlBytes)
	if !strings.Contains(html, "74ACDF") || !strings.Contains(html, "F6B40E") {
		t.Fatal("index.html favicon missing Argentina palette accents (#74ACDF / #F6B40E)")
	}
}
