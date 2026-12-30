package golang

import (
	"context"
	"testing"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

func TestGoASTRulesPorcelainTrimSpace(t *testing.T) {
	adapter := NewAdapter(domain.GoLanguageConfig{Enabled: true, GoFmt: true, GoVet: true})

	cases := []struct {
		name     string
		path     string
		content  string
		wantKind domain.DecisionKind
	}{
		{
			name:     "deny split trimspace on porcelain output",
			path:     "classifier.go",
			content:  "package p\n\nimport (\n\t\"os/exec\"\n\t\"strings\"\n)\n\nfunc f() []string {\n\tout, _ := exec.Command(\"git\", \"status\", \"--porcelain\").Output()\n\treturn strings.Split(strings.TrimSpace(string(out)), \"\\n\")\n}\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "deny trimspace on porcelain string(out)",
			path:     "classifier.go",
			content:  "package p\n\nimport (\n\t\"os/exec\"\n\t\"strings\"\n)\n\nfunc f() string {\n\tout, _ := exec.Command(\"git\", \"status\", \"--porcelain=v1\").Output()\n\treturn strings.TrimSpace(string(out))\n}\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "deny trimspace on var assigned from Output",
			path:     "classifier.go",
			content:  "package p\n\nimport (\n\t\"os/exec\"\n\t\"strings\"\n)\n\nfunc f() string {\n\tout, _ := exec.Command(\"git\", \"status\", \"--porcelain\").CombinedOutput()\n\treturn strings.TrimSpace(out)\n}\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "allow trimright on porcelain output",
			path:     "classifier.go",
			content:  "package p\nimport (\"os/exec\"; \"strings\")\nfunc f() []string {\n\tout, _ := exec.Command(\"git\", \"status\", \"--porcelain\").Output()\n\treturn strings.Split(strings.TrimRight(string(out), \"\\r\\n\"), \"\\n\")\n}\n",
			wantKind: domain.DecisionAllow,
		},
		{
			name:     "allow trimspace without porcelain",
			path:     "normal.go",
			content:  "package p\nimport \"strings\"\nfunc f(name string) string { return strings.TrimSpace(name) }\n",
			wantKind: domain.DecisionAllow,
		},
		{
			name:     "skip test files",
			path:     "classifier_test.go",
			content:  "package p\nimport (\"os/exec\"; \"strings\")\nfunc f() string {\n\tout, _ := exec.Command(\"git\", \"status\", \"--porcelain\").Output()\n\treturn strings.TrimSpace(string(out))\n}\n",
			wantKind: domain.DecisionAllow,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vf := domain.VirtualFile{Path: tc.path, Content: tc.content}
			got := runGoASTRules(vf)
			if got.Kind != tc.wantKind {
				t.Fatalf("got %s (%s: %s), want %s", got.Kind, got.Rule, got.Reason, tc.wantKind)
			}
			if tc.wantKind == domain.DecisionDeny {
				if got.Rule != rulePorcelainTrimSpace {
					t.Fatalf("got rule %q, want %q", got.Rule, rulePorcelainTrimSpace)
				}
				for _, mode := range []domain.ExecutionMode{domain.ModeHook, domain.ModeCheck} {
					d := adapter.PreWrite(context.Background(), vf, mode)
					if d.Kind != domain.DecisionDeny || d.Rule != rulePorcelainTrimSpace {
						t.Fatalf("PreWrite(%s): got %s (%s), want deny (%s)", mode, d.Kind, d.Rule, rulePorcelainTrimSpace)
					}
				}
			}
		})
	}
}

func TestGoASTRulesANSISprintfPad(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantKind domain.DecisionKind
	}{
		{
			name:     "deny left padded Render",
			content:  "package p\nimport \"fmt\"\nfunc r(s interface{ Render(string) string }) string { return fmt.Sprintf(\"%-26s\", s.Render(\"foo\")) }\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "deny right padded badge Render",
			content:  "package p\nimport \"fmt\"\nfunc r(b interface{ Render(string) string }, x string) string { return fmt.Sprintf(\"%12s\", b.Render(x)) }\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "deny padded ANSI escape literal",
			content:  "package p\nimport \"fmt\"\nfunc r() string { return fmt.Sprintf(\"%-10s\", \"\\x1b[31mhi\\x1b[0m\") }\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "allow unpadded %s with Render",
			content:  "package p\nimport \"fmt\"\nfunc r(s interface{ Render(string) string }) string { return fmt.Sprintf(\"%s %s\", s.Render(\"a\"), s.Render(\"b\")) }\n",
			wantKind: domain.DecisionAllow,
		},
		{
			name:     "allow padded plain string",
			content:  "package p\nimport \"fmt\"\nfunc r(plain string) string { return fmt.Sprintf(\"%-26s\", plain) }\n",
			wantKind: domain.DecisionAllow,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runGoASTRules(domain.VirtualFile{Path: "render.go", Content: tc.content})
			if got.Kind != tc.wantKind {
				t.Fatalf("got %s (%s: %s), want %s", got.Kind, got.Rule, got.Reason, tc.wantKind)
			}
			if tc.wantKind == domain.DecisionDeny && got.Rule != ruleANSISprintfPad {
				t.Fatalf("got rule %q, want %q", got.Rule, ruleANSISprintfPad)
			}
		})
	}
}

func TestGoASTRulesMutexBlockingIO(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantKind domain.DecisionKind
	}{
		{
			name:     "deny http.Get under Lock",
			content:  "package p\nimport (\"net/http\"; \"sync\")\nfunc f(mu *sync.Mutex, u string) {\n\tmu.Lock()\n\tdefer mu.Unlock()\n\t_, _ = http.Get(u)\n}\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "deny filepath.WalkDir under r.mu.Lock",
			content:  "package p\nimport (\"io/fs\"; \"path/filepath\"; \"sync\")\ntype R struct{ mu sync.Mutex }\nfunc (r *R) f(root string) {\n\tr.mu.Lock()\n\tdefer r.mu.Unlock()\n\t_ = filepath.WalkDir(root, func(string, fs.DirEntry, error) error { return nil })\n}\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "deny exec.Command under RLock",
			content:  "package p\nimport (\"os/exec\"; \"sync\")\ntype R struct{ mu sync.RWMutex }\nfunc (r *R) f() {\n\tr.mu.RLock()\n\tdefer r.mu.RUnlock()\n\t_ = exec.Command(\"git\", \"status\")\n}\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "deny httpClient.Do under Lock",
			content:  "package p\nimport (\"net/http\"; \"sync\")\ntype R struct{ mu sync.Mutex }\nfunc (r *R) f(httpClient *http.Client, req *http.Request) {\n\tr.mu.Lock()\n\tdefer r.mu.Unlock()\n\t_, _ = httpClient.Do(req)\n}\n",
			wantKind: domain.DecisionDeny,
		},
		{
			name:     "allow Unlock before http.Get",
			content:  "package p\nimport (\"net/http\"; \"sync\")\ntype R struct{ mu sync.Mutex }\nfunc (r *R) f(u string) {\n\tr.mu.Lock()\n\ts := u\n\tr.mu.Unlock()\n\t_, _ = http.Get(s)\n}\n",
			wantKind: domain.DecisionAllow,
		},
		{
			name:     "allow os.WriteFile under Lock",
			content:  "package p\nimport (\"os\"; \"sync\")\ntype S struct{ mu sync.Mutex }\nfunc (s *S) f(p string, b []byte) {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n\t_ = os.WriteFile(p, b, 0o644)\n}\n",
			wantKind: domain.DecisionAllow,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runGoASTRules(domain.VirtualFile{Path: "resolver.go", Content: tc.content})
			if got.Kind != tc.wantKind {
				t.Fatalf("got %s (%s: %s), want %s", got.Kind, got.Rule, got.Reason, tc.wantKind)
			}
			if tc.wantKind == domain.DecisionDeny && got.Rule != ruleMutexBlockingIO {
				t.Fatalf("got rule %q, want %q", got.Rule, ruleMutexBlockingIO)
			}
		})
	}
}

func TestGoASTRulesSyntaxErrorDoesNotPanic(t *testing.T) {
	got := runGoASTRules(domain.VirtualFile{Path: "broken.go", Content: "package p\nfunc Broken( {\n"})
	if got.Kind != domain.DecisionAllow {
		t.Fatalf("expected allow (let gofmt handle syntax error), got %s (%s: %s)", got.Kind, got.Rule, got.Reason)
	}
}
