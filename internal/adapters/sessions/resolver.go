package sessions

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/pinedamg/orchestrAR/internal/core/app"
	"github.com/pinedamg/orchestrAR/internal/core/ports"
)

const negativeCacheTTL = 60 * time.Second

type cachedTitle struct {
	val       string
	expiresAt time.Time
}

type Options struct {
	HomeDir, AntigravityLSAddr, AntigravityCSRF string
	HTTPClient                                  *http.Client
	CacheTTL                                    time.Duration
}

type Resolver struct {
	opts   Options
	mu     sync.Mutex
	titles map[string]cachedTitle
}

var (
	defaultOnce     sync.Once
	defaultResolver *Resolver
)

func DefaultResolver() *Resolver {
	defaultOnce.Do(func() { defaultResolver = NewResolver(Options{}) })
	return defaultResolver
}

func NewResolver(opts Options) *Resolver {
	if opts.HomeDir == "" {
		opts.HomeDir, _ = os.UserHomeDir()
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 150 * time.Millisecond}
	}
	if opts.CacheTTL <= 0 {
		opts.CacheTTL = 15 * time.Second
	}
	return &Resolver{opts: opts, titles: make(map[string]cachedTitle)}
}

func (r *Resolver) EnrichNormalized(entries []ports.TelemetryEntry) []ports.TelemetryEntry {
	out := make([]ports.TelemetryEntry, len(entries))
	for i, e := range entries {
		out[i] = app.NormalizeEntry(e)
	}
	return r.EnrichEntries(out)
}

func (r *Resolver) EnrichEntries(entries []ports.TelemetryEntry) []ports.TelemetryEntry {
	out := append([]ports.TelemetryEntry(nil), entries...)
	titles := r.ResolveTitles(out)
	for i := range out {
		if out[i].SessionTitle == "" {
			out[i].SessionTitle = titles[strings.TrimSpace(out[i].ConversationID)]
		}
	}
	return out
}

func (r *Resolver) ResolveTitles(entries []ports.TelemetryEntry) map[string]string {
	want := make(map[string]string)
	for _, e := range entries {
		id := strings.TrimSpace(e.ConversationID)
		if id == "" || id == "_cli" || id == "_check" || id == "unknown" || e.SessionTitle != "" {
			continue
		}
		if _, ok := want[id]; !ok {
			want[id] = strings.ToLower(strings.TrimSpace(e.Provider))
		}
	}

	now := time.Now()
	missing := make(map[string]string)
	r.mu.Lock()
	for id, prov := range want {
		if ct, ok := r.titles[id]; !ok || !now.Before(ct.expiresAt) {
			missing[id] = prov
		}
	}
	if len(missing) == 0 {
		snap := snapshotTitles(r.titles)
		r.mu.Unlock()
		return snap
	}
	r.mu.Unlock()

	resolved := r.resolveMissing(missing)
	expAt := time.Now()
	r.mu.Lock()
	for id, title := range resolved {
		ttl := negativeCacheTTL
		if title != "" {
			ttl = r.opts.CacheTTL
		}
		r.titles[id] = cachedTitle{val: title, expiresAt: expAt.Add(ttl)}
	}
	snap := snapshotTitles(r.titles)
	r.mu.Unlock()
	return snap
}

func (r *Resolver) resolveMissing(missing map[string]string) map[string]string {
	out := make(map[string]string, len(missing))
	var cxIDs, agIDs []string
	for id, prov := range missing {
		switch prov {
		case "claude":
			out[id] = sanitizeTitle(r.resolveClaude(id))
		case "codex", "agentplugins":
			cxIDs = append(cxIDs, id)
		default:
			agIDs = append(agIDs, id)
		}
	}

	if len(cxIDs) > 0 {
		cxIdx := r.loadCodexIndex()
		var unresolved []string
		for _, id := range cxIDs {
			if t := sanitizeTitle(cxIdx[id]); t != "" {
				out[id] = t
			} else {
				unresolved = append(unresolved, id)
			}
		}
		rollouts := r.findCodexRollouts(unresolved)
		for _, id := range unresolved {
			out[id] = sanitizeTitle(readCodexRollout(rollouts[id]))
		}
	}

	if len(agIDs) > 0 {
		agLS := r.fetchAntigravityLS()
		for _, id := range agIDs {
			t := agLS[id]
			if t == "" {
				t = r.resolveAntigravityOffline(id)
			}
			out[id] = sanitizeTitle(t)
		}
	}
	return out
}

func (r *Resolver) fetchAntigravityLS() map[string]string {
	out := make(map[string]string)
	addr := strings.TrimSpace(r.opts.AntigravityLSAddr)
	if addr == "" {
		addr = strings.TrimSpace(os.Getenv("ANTIGRAVITY_LS_ADDRESS"))
	}
	csrf := strings.TrimSpace(r.opts.AntigravityCSRF)
	if csrf == "" {
		csrf = strings.TrimSpace(os.Getenv("ANTIGRAVITY_CSRF_TOKEN"))
	}
	if addr == "" || csrf == "" || r.opts.HTTPClient == nil {
		return out
	}
	if !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
		addr = "http://" + addr
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(addr, "/")+"/product.v1.ConversationService/ListConversations", bytes.NewReader([]byte(`{"pageSize":100,"includeArchived":true}`)))
	if err != nil {
		return out
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("x-antigravity-csrf-token", csrf)
	resp, err := r.opts.HTTPClient.Do(req)
	if err != nil || resp == nil {
		return out
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return out
	}
	var body struct {
		Conversations []struct {
			ID, ConversationID string
			Annotations        struct{ Title string }
			State              struct{ Summary string }
		}
	}
	if json.NewDecoder(resp.Body).Decode(&body) == nil {
		for _, c := range body.Conversations {
			if id, t := firstNonEmpty(c.ID, c.ConversationID), firstNonEmpty(c.Annotations.Title, c.State.Summary); id != "" && t != "" {
				out[id] = t
			}
		}
	}
	return out
}

func snapshotTitles(cache map[string]cachedTitle) map[string]string {
	out := make(map[string]string, len(cache))
	for k, v := range cache {
		if v.val != "" {
			out[k] = v.val
		}
	}
	return out
}
