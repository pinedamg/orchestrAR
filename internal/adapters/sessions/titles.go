package sessions

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	claudeTailBytes = 256 * 1024
	maxJSONLLine    = 512 * 1024
)

type jsonlRec struct {
	Type, ID, CustomTitle, AITitle, Summary, Title, Content string
	ThreadName                                              string `json:"thread_name"`
	Message                                                 struct{ Content json.RawMessage }
	Payload                                                 struct {
		Title, Role string
		ThreadName  string `json:"thread_name"`
		Content     json.RawMessage
	}
}

func DisplayName(id, title string) string {
	if s := sanitizeTitle(title); s != "" {
		return s
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "unknown" {
		return "-"
	}
	if rs := []rune(id); len(rs) > 8 {
		return string(rs[:8])
	}
	return id
}

func (r *Resolver) resolveClaude(id string) string {
	if r.opts.HomeDir == "" {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(r.opts.HomeDir, ".claude", "projects", "*", id+".jsonl"))
	if len(matches) == 0 {
		return ""
	}
	var custom, ai, sum, user string
	scanJSONLTail(matches[0], claudeTailBytes, func(rec *jsonlRec) bool {
		switch rec.Type {
		case "custom-title":
			custom = firstNonEmpty(rec.CustomTitle, custom)
		case "ai-title":
			ai = firstNonEmpty(rec.AITitle, ai)
		case "summary":
			sum = firstNonEmpty(rec.Summary, sum)
		case "user":
			if t := extractContent(rec.Message.Content); !isClaudeWrapper(t) {
				user = firstNonEmpty(user, t)
			}
		}
		return true
	})
	if t := firstNonEmpty(custom, ai, sum); t != "" {
		return t
	}
	if user != "" {
		return user
	}
	scanJSONL(matches[0], 500, func(rec *jsonlRec) bool {
		if rec.Type == "user" {
			if t := extractContent(rec.Message.Content); !isClaudeWrapper(t) && strings.TrimSpace(t) != "" {
				user = t
				return false
			}
		}
		return true
	})
	return user
}

func isClaudeWrapper(s string) bool {
	t := strings.TrimSpace(s)
	return strings.HasPrefix(t, "<command-name>") || strings.HasPrefix(t, "<ide_opened_file>")
}

func (r *Resolver) loadCodexIndex() map[string]string {
	out := make(map[string]string)
	if r.opts.HomeDir == "" {
		return out
	}
	scanJSONL(filepath.Join(r.opts.HomeDir, ".codex", "session_index.jsonl"), 5000, func(rec *jsonlRec) bool {
		if t := firstNonEmpty(rec.ThreadName, rec.Title); rec.ID != "" && t != "" {
			out[rec.ID] = t
		}
		return true
	})
	return out
}

func (r *Resolver) findCodexRollouts(ids []string) map[string]string {
	found := make(map[string]string, len(ids))
	if r.opts.HomeDir == "" || len(ids) == 0 {
		return found
	}
	need := make(map[string]string, len(ids))
	for _, id := range ids {
		need["-"+id+".jsonl"] = id
	}
	_ = filepath.WalkDir(filepath.Join(r.opts.HomeDir, ".codex", "sessions"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") {
			return nil
		}
		for suffix, id := range need {
			if strings.HasSuffix(name, suffix) {
				found[id] = p
				delete(need, suffix)
				if len(need) == 0 {
					return fs.SkipAll
				}
				break
			}
		}
		return nil
	})
	return found
}

func readCodexRollout(path string) string {
	var title, user string
	scanJSONL(path, 80, func(rec *jsonlRec) bool {
		if rec.Type == "session_meta" {
			if title = firstNonEmpty(rec.ThreadName, rec.Title, rec.Payload.ThreadName, rec.Payload.Title); title != "" {
				return false
			}
		}
		if user == "" && (rec.Type == "user" || rec.Payload.Role == "user") {
			user = firstNonEmpty(extractContent(rec.Message.Content), extractContent(rec.Payload.Content))
		}
		return true
	})
	return firstNonEmpty(title, user)
}

func (r *Resolver) resolveAntigravityOffline(id string) string {
	if r.opts.HomeDir == "" {
		return ""
	}
	for _, sub := range []string{"antigravity-cli", "antigravity", "antigravity-ide"} {
		var found string
		scanJSONL(filepath.Join(r.opts.HomeDir, ".gemini", sub, "brain", id, ".system_generated", "logs", "transcript.jsonl"), 80, func(rec *jsonlRec) bool {
			if rec.Type == "USER_INPUT" && strings.TrimSpace(rec.Content) != "" {
				found = rec.Content
				return false
			}
			return true
		})
		if found != "" {
			return found
		}
	}
	return ""
}

func scanJSONL(path string, maxLines int, fn func(*jsonlRec) bool) {
	if path == "" {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	readJSONLLines(bufio.NewReaderSize(f, 16*1024), maxLines, fn)
}

func scanJSONLTail(path string, tailBytes int64, fn func(*jsonlRec) bool) {
	if path == "" {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	skipFirst := false
	if st.Size() > tailBytes {
		if _, err := f.Seek(st.Size()-tailBytes, io.SeekStart); err != nil {
			return
		}
		skipFirst = true
	}
	br := bufio.NewReaderSize(f, 16*1024)
	if skipFirst {
		_, _ = br.ReadBytes('\n')
	}
	readJSONLLines(br, 50000, fn)
}

func readJSONLLines(br *bufio.Reader, maxLines int, fn func(*jsonlRec) bool) {
	for n := 0; n < maxLines; n++ {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 && len(line) <= maxJSONLLine {
			var rec jsonlRec
			if json.Unmarshal(line, &rec) == nil && !fn(&rec) {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func extractContent(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct{ Text string }
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if strings.TrimSpace(b.Text) != "" {
				return b.Text
			}
		}
	}
	return ""
}

func sanitizeTitle(s string) string {
	if start := strings.Index(s, "<USER_REQUEST>"); start >= 0 {
		rest := s[start+len("<USER_REQUEST>"):]
		if end := strings.Index(rest, "</USER_REQUEST>"); end >= 0 {
			s = rest[:end]
		} else {
			s = rest
		}
	}
	s = strings.Join(strings.Fields(strings.NewReplacer("**", "", "#", " ").Replace(s)), " ")
	if rs := []rune(s); len(rs) > 48 {
		return string(rs[:48])
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
