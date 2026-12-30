package sessions

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestResolveClaudePriority(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", "demo")

	writeTestFile(t, filepath.Join(proj, "c-custom.jsonl"), strings.Join([]string{
		`{"type":"user","message":{"content":"first user prompt"}}`,
		`{"type":"summary","summary":"old summary"}`,
		`{"type":"ai-title","aiTitle":"ai title"}`,
		`{"type":"custom-title","customTitle":"custom one"}`,
		`{"type":"custom-title","customTitle":"custom latest"}`,
	}, "\n"))

	writeTestFile(t, filepath.Join(proj, "c-ai.jsonl"), strings.Join([]string{
		`{"type":"user","message":{"content":"prompt"}}`,
		`{"type":"summary","summary":"sum"}`,
		`{"type":"ai-title","aiTitle":"ai first"}`,
		`{"type":"ai-title","aiTitle":"ai latest"}`,
	}, "\n"))

	writeTestFile(t, filepath.Join(proj, "c-sum.jsonl"), strings.Join([]string{
		`{"type":"user","message":{"content":"prompt"}}`,
		`{"type":"summary","summary":"sum first"}`,
		`{"type":"summary","summary":"sum latest"}`,
	}, "\n"))

	writeTestFile(t, filepath.Join(proj, "c-user.jsonl"), strings.Join([]string{
		`{"type":"user","message":{"content":[{"type":"text","text":"# Fix **auth** bug now"}]}}`,
	}, "\n"))

	r := NewResolver(Options{HomeDir: home})
	entries := []ports.TelemetryEntry{
		{ConversationID: "c-custom", Provider: "claude"},
		{ConversationID: "c-ai", Provider: "claude"},
		{ConversationID: "c-sum", Provider: "claude"},
		{ConversationID: "c-user", Provider: "claude"},
		{ConversationID: "_cli", Provider: "claude"},
		{ConversationID: "_check", Provider: "claude"},
	}

	got := r.ResolveTitles(entries)
	want := map[string]string{
		"c-custom": "custom latest",
		"c-ai":     "ai latest",
		"c-sum":    "sum latest",
		"c-user":   "Fix auth bug now",
	}
	for id, exp := range want {
		if got[id] != exp {
			t.Errorf("id=%s got=%q want=%q", id, got[id], exp)
		}
	}
	if _, ok := got["_cli"]; ok {
		t.Errorf("_cli should be ignored")
	}
	if _, ok := got["_check"]; ok {
		t.Errorf("_check should be ignored")
	}
}

func TestResolveCodexIndexAndRollout(t *testing.T) {
	home := t.TempDir()
	writeTestFile(t, filepath.Join(home, ".codex", "session_index.jsonl"), strings.Join([]string{
		`{"id":"cx-1","thread_name":"Index Thread"}`,
		`{"id":"cx-2","title":"Index Title Fallback"}`,
	}, "\n"))

	writeTestFile(t, filepath.Join(home, ".codex", "sessions", "2026", "12", "rollout-2026-cx-meta.jsonl"), strings.Join([]string{
		`{"type":"session_meta","payload":{"thread_name":"Meta Thread Name"}}`,
	}, "\n"))

	writeTestFile(t, filepath.Join(home, ".codex", "sessions", "2026", "12", "rollout-2026-cx-user.jsonl"), strings.Join([]string{
		`{"type":"session_meta","payload":{"id":"cx-user"}}`,
		`{"type":"user","message":{"content":"Refactor **cache** layer"}}`,
	}, "\n"))

	r := NewResolver(Options{HomeDir: home})
	got := r.ResolveTitles([]ports.TelemetryEntry{
		{ConversationID: "cx-1", Provider: "codex"},
		{ConversationID: "cx-2", Provider: "agentplugins"},
		{ConversationID: "cx-meta", Provider: "codex"},
		{ConversationID: "cx-user", Provider: "codex"},
	})

	want := map[string]string{
		"cx-1":    "Index Thread",
		"cx-2":    "Index Title Fallback",
		"cx-meta": "Meta Thread Name",
		"cx-user": "Refactor cache layer",
	}
	for id, exp := range want {
		if got[id] != exp {
			t.Errorf("id=%s got=%q want=%q", id, got[id], exp)
		}
	}
}

func TestResolveAntigravityLSAndOfflineFallback(t *testing.T) {
	home := t.TempDir()
	var gotCSRF, gotProto, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotCSRF = r.Header.Get("x-antigravity-csrf-token")
		gotProto = r.Header.Get("Connect-Protocol-Version")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"conversations":[
			{"id":"ag-title","annotations":{"title":"LS Title"},"state":{"summary":"Ignored"}},
			{"id":"ag-sum","annotations":{},"state":{"summary":"LS Summary"}}
		]}`))
	}))
	defer srv.Close()

	longPrompt := "<USER_REQUEST>\n# **Plan**   " + strings.Repeat("a", 60) + "\n</USER_REQUEST>"
	transcriptPath := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "ag-offline", ".system_generated", "logs", "transcript.jsonl")
	b, _ := json.Marshal(map[string]string{"type": "USER_INPUT", "content": longPrompt})
	writeTestFile(t, transcriptPath, string(b)+"\n")

	r := NewResolver(Options{
		HomeDir:           home,
		AntigravityLSAddr: strings.TrimPrefix(srv.URL, "http://"),
		AntigravityCSRF:   "secret-token",
		HTTPClient:        &http.Client{Timeout: 2 * time.Second},
	})

	got := r.ResolveTitles([]ports.TelemetryEntry{
		{ConversationID: "ag-title", Provider: "antigravity"},
		{ConversationID: "ag-sum", Provider: ""},
		{ConversationID: "ag-offline", Provider: "antigravity"},
	})

	if gotPath != "/product.v1.ConversationService/ListConversations" {
		t.Errorf("unexpected path: %s", gotPath)
	}
	if gotCSRF != "secret-token" || gotProto != "1" {
		t.Errorf("unexpected headers csrf=%q proto=%q", gotCSRF, gotProto)
	}
	if gotBody["pageSize"] != float64(100) || gotBody["includeArchived"] != true {
		t.Errorf("unexpected body: %#v", gotBody)
	}
	if got["ag-title"] != "LS Title" {
		t.Errorf("ag-title got=%q want=%q", got["ag-title"], "LS Title")
	}
	if got["ag-sum"] != "LS Summary" {
		t.Errorf("ag-sum got=%q want=%q", got["ag-sum"], "LS Summary")
	}
	off := got["ag-offline"]
	if !strings.HasPrefix(off, "Plan aaa") || len([]rune(off)) != 48 {
		t.Errorf("ag-offline got=%q (len=%d)", off, len([]rune(off)))
	}
}

func TestDisplayNameAndEnrichEntries(t *testing.T) {
	cases := []struct {
		id, title, want string
	}{
		{"abcdef123456", "  # **My Title**  ", "My Title"},
		{"abcdef123456", "", "abcdef12"},
		{"short", "", "short"},
		{"", "", "-"},
		{"unknown", "", "-"},
		{"   ", "   ", "-"},
	}
	for _, tc := range cases {
		if got := DisplayName(tc.id, tc.title); got != tc.want {
			t.Errorf("DisplayName(%q, %q) = %q, want %q", tc.id, tc.title, got, tc.want)
		}
	}

	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", "p")
	writeTestFile(t, filepath.Join(proj, "id-1.jsonl"), `{"type":"custom-title","customTitle":"Resolved Title"}`+"\n")

	r := NewResolver(Options{HomeDir: home})
	entries := []ports.TelemetryEntry{
		{ConversationID: "id-1", Provider: "claude", SessionTitle: "Preset Title"},
		{ConversationID: "id-1", Provider: "claude"},
	}
	enriched := r.EnrichEntries(entries)
	if entries[1].SessionTitle != "" {
		t.Errorf("EnrichEntries mutated original slice")
	}
	if enriched[0].SessionTitle != "Preset Title" {
		t.Errorf("pre-populated title overwritten: %q", enriched[0].SessionTitle)
	}
	if enriched[1].SessionTitle != "Resolved Title" {
		t.Errorf("empty title not populated: %q", enriched[1].SessionTitle)
	}
}

func TestNegativeCacheAvoidsRepeatHTTP(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"conversations":[]}`))
	}))
	defer srv.Close()

	r := NewResolver(Options{
		HomeDir:           t.TempDir(),
		AntigravityLSAddr: strings.TrimPrefix(srv.URL, "http://"),
		AntigravityCSRF:   "tok",
		CacheTTL:          15 * time.Second,
		HTTPClient:        &http.Client{Timeout: time.Second},
	})
	entries := []ports.TelemetryEntry{
		{ConversationID: "missing-id", Provider: "antigravity"},
		{ConversationID: "unknown", Provider: "antigravity"},
	}
	r.ResolveTitles(entries)
	r.ResolveTitles(entries)
	if hits.Load() != 1 {
		t.Errorf("expected 1 HTTP call due to negative cache, got %d", hits.Load())
	}
	if got := r.ResolveTitles(entries); len(got) != 0 {
		t.Errorf("expected empty map for unresolved/unknown IDs, got %#v", got)
	}
}

func TestClaudeOversizedLineAndLateCustomTitle(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", "demo")
	huge := `{"type":"assistant","message":{"content":"` + strings.Repeat("x", 600*1024) + `"}}`
	content := strings.Join([]string{
		`{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`,
		huge,
		`{"type":"custom-title","customTitle":"Late Real Title"}`,
	}, "\n") + "\n"
	writeTestFile(t, filepath.Join(proj, "c-big.jsonl"), content)

	r := NewResolver(Options{HomeDir: home})
	got := r.ResolveTitles([]ports.TelemetryEntry{{ConversationID: "c-big", Provider: "claude"}})
	if got["c-big"] != "Late Real Title" {
		t.Errorf("got=%q want=%q", got["c-big"], "Late Real Title")
	}
}

func TestEnrichNormalizedAndWrapperSanitizeAndRuneDisplay(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", "demo")
	writeTestFile(t, filepath.Join(proj, "legacy-1.jsonl"), `{"type":"custom-title","customTitle":"Legacy Claude"}`+"\n")

	r := NewResolver(Options{HomeDir: home})
	entries := []ports.TelemetryEntry{{ConversationID: " legacy-1 ", Provider: "", ToolName: "Bash"}}
	enriched := r.EnrichNormalized(entries)
	if enriched[0].Provider != "claude" {
		t.Errorf("expected normalized provider claude, got %q", enriched[0].Provider)
	}
	if enriched[0].SessionTitle != "Legacy Claude" {
		t.Errorf("expected Legacy Claude, got %q", enriched[0].SessionTitle)
	}

	wrapped := "<ADDITIONAL_METADATA>meta</ADDITIONAL_METADATA>\n<SYSTEM_MESSAGE>sys</SYSTEM_MESSAGE>\n<USER_REQUEST>\n# **Real Prompt**\n</USER_REQUEST>"
	if got := sanitizeTitle(wrapped); got != "Real Prompt" {
		t.Errorf("sanitizeTitle got=%q want=%q", got, "Real Prompt")
	}
	if got := DisplayName("áéíóúñüçXYZ", ""); got != "áéíóúñüç" {
		t.Errorf("DisplayName rune truncation got=%q want=%q", got, "áéíóúñüç")
	}
}
